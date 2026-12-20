package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

func (s *Server) deliveries(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	role, _ := ctx.Value(teamRoleKey{}).(string)
	team := r.Header.Get("X-Runloom-Team")
	edit := role == "admin" || role == "editor"
	fail := func(status int, msg string) { writeError(w, status, errors.New(msg)) }
	if !webhooks.Settings().Enabled || team == "" || (!edit && role != "viewer") ||
		(!edit && r.Method != "GET") {
		fail(403, "insufficient webhook permissions")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	q := r.URL.Query()
	runID := q.Get("run_id")
	if len(q["run_id"]) != 1 || strings.TrimSpace(runID) == "" {
		fail(422, "supply exactly one Temporal run_id")
		return
	}
	a := &webhooks.Activities{Client: s.temporal}
	if s.fileStorage != nil && s.fileStorage.vault != nil {
		a.Sender = &webhooks.Sender{Vault: s.fileStorage.vault}
	}
	if r.Method == "GET" {
		rows, err := webhooks.RunRows(ctx, s.modules, runID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		names := map[string]string{}
		items := []webhooks.Row{}
		counts := map[string]int{}
		for _, d := range rows {
			match := func(k, v string) bool { return q.Get(k) == "" || q.Get(k) == v }
			names[d.Destination] = d.Destination
			if !match("workflow_id", d.WorkflowID) || !match("destination_id", d.Destination) ||
				!match("event", d.Event) ||
				!match("id", d.ID) {
				continue
			}
			if q.Get("failed") == "true" && d.Status != "failed" && d.Status != "expired" {
				continue
			}
			d.Payload = ""
			if q.Get("id") != "" {
				detail := map[string]any{"delivery": d}
				if edit && a.Sender != nil && allowHookPayload(r) {
					if _, _, msg, e := a.Read(
						ctx,
						s.modules,
						webhooks.Ref{Team: team, ID: d.ID},
					); e == nil &&
						json.Valid(msg.Body) {
						detail["payload"] = json.RawMessage(msg.Body)
						s.audit(
							store.AuditEvent{
								Actor:     requestActor(r, "api-user"),
								EventType: "webhook.payload",
								Payload:   map[string]string{"run_id": runID, "delivery_id": d.ID},
							},
						)
					}
				}
				writeJSON(w, 200, detail)
				return
			}
			counts[d.Status]++
			if match("status", d.Status) {
				items = append(items, d)
			}
		}
		if q.Get("id") != "" {
			fail(404, "delivery unavailable")
			return
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].Created.Equal(items[j].Created) {
				return items[i].ID > items[j].ID
			}
			return items[i].Created.After(items[j].Created)
		})
		if len(names) > 0 {
			targets, _, err := webhooks.Targets(ctx, s.modules)
			if err != nil {
				writeStoreError(w, err)
				return
			}
			for id := range names {
				if t, ok := targets[id]; ok {
					names[id] = t.Name
				}
			}
		}
		offset, _ := strconv.Atoi(q.Get("offset"))
		offset = max(0, min(offset, len(items)))
		writeJSON(
			w,
			200,
			map[string]any{
				"items":        items[offset:min(offset+25, len(items))],
				"total":        len(items),
				"counts":       counts,
				"destinations": names,
			},
		)
		return
	}
	var input struct {
		Action  string   `json:"action"`
		IDs     []string `json:"ids"`
		Request string   `json:"request_id"`
	}
	if decodeJSON(w, r, &input) != nil || len(input.IDs) == 0 || len(input.IDs) > 100 ||
		!slices.Contains([]string{"replay", "retry", "cancel"}, input.Action) {
		fail(422, "choose an action and 1–100 deliveries")
		return
	}
	if input.Request == "" {
		input.Request = uuid.NewString()
	}
	if uuid.Validate(input.Request) != nil || len(input.Request) != 36 {
		fail(422, "invalid replay request ID")
		return
	}
	if a.Sender == nil || s.temporal == nil {
		fail(503, "delivery service unavailable")
		return
	}
	targets, _, err := webhooks.Targets(ctx, s.modules)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	env, err := s.modules.Projects.Environment(ctx)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	results := map[string]string{}
	for _, id := range input.IDs {
		if _, seen := results[id]; seen {
			continue
		}
		results[id] = "unavailable"
		d, j, m, e := a.Read(ctx, s.modules, webhooks.Ref{Team: team, ID: id})
		if e != nil || j.Team != team || d.RunID != runID || j.RunID != runID || j.Key() != id ||
			d.ID != id {
			continue
		}
		if input.Action == "replay" {
			if d.Active() {
				results[id] = "still active"
				continue
			}
			t, ok := targets[d.Destination]
			fresh, e := webhooks.Resolve(t.Destination, env)
			if !ok || t.Status != "active" || e != nil || fresh.EndpointHash() != m.EndpointHash() {
				results[id] = "destination inactive or changed"
				continue
			}
			j.Replay = "-" + input.Request
			j.At = time.Now().UTC()
			j.EndpointHash = m.EndpointHash()
			err = a.Launch(ctx, j)
		} else {
			if !d.Active() ||
				(input.Action == "retry" && d.Status != "retrying" && d.Status != "suspended") {
				results[id] = "action unavailable"
				continue
			}
			err = s.temporal.SignalWorkflow(ctx, j.Key(), "", "control", input.Action)
		}
		if err != nil {
			results[id] = "dispatch failed"
			continue
		}
		results[id] = "accepted"
		s.audit(
			store.AuditEvent{
				Actor:     requestActor(r, "api-user"),
				EventType: "webhook." + input.Action,
				Payload: map[string]string{
					"run_id":      runID,
					"delivery_id": id,
					"request_id":  input.Request,
				},
			},
		)
	}
	writeJSON(w, 200, map[string]any{"results": results, "request_id": input.Request})
}
