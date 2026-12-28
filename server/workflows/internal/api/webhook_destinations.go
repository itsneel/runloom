package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/privatehttp"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

func (s *Server) checkSubscriptions(r *http.Request, d model.Definition) error {
	return s.checkHookTargets(r, d.Webhooks)
}

func (s *Server) checkHookTargets(r *http.Request, groups ...[]model.Subscription) error {
	opts := webhooks.Settings()
	var targets map[string]webhooks.Target
	for _, subs := range groups {
		if len(subs) == 0 {
			continue
		}
		if !opts.Enabled || len(subs) > opts.MaxSubscriptionsPerWorkflow {
			return errors.New("webhook subscriptions disabled or over limit")
		}
		if targets == nil {
			var err error
			targets, _, err = webhooks.Targets(r.Context(), s.modules)
			if err != nil {
				return err
			}
		}
		for _, sub := range subs {
			if t, ok := targets[sub.Destination]; sub.Enabled && (!ok || t.Status == "disabled") {
				return fmt.Errorf("webhook %s needs an available destination", sub.ID)
			}
		}
	}
	if targets != nil && s.temporal != nil {
		return webhooks.EnsureSchedule(r.Context(), s.temporal, r.Header.Get("X-Runloom-Team"))
	}
	return nil
}

func (s *Server) destinations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	opts := webhooks.Settings()
	role, _ := ctx.Value(teamRoleKey{}).(string)
	team := r.Header.Get("X-Runloom-Team")
	id, action := r.PathValue("id"), r.PathValue("action")
	fail := func(code int, msg string) { writeError(w, code, errors.New(msg)) }
	if team == "" || role == "" || !opts.Enabled {
		fail(403, "webhooks unavailable")
		return
	}
	all, rev, err := webhooks.Targets(ctx, s.modules)
	if err != nil {
		fail(503, "destination storage unavailable")
		return
	}
	if r.Method == "GET" {
		items := []webhooks.Destination{}
		effective := make(map[string]model.HookPolicy, len(all))
		for _, t := range all {
			d := t.Destination
			if role == "viewer" {
				d = webhooks.Destination{ID: d.ID, Name: d.Name, Status: d.Status}
			} else {
				effective[d.ID] = opts.EffectiveDelivery(d.Policy)
			}
			items = append(items, d)
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		used := map[string]map[string]string{}
		if r.URL.Query().Get("usage") == "true" {
			err = s.modules.Catalog.VisitDefinitions(ctx, func(d model.Definition) error {
				for _, h := range d.Webhooks {
					if used[h.Destination] == nil {
						used[h.Destination] = map[string]string{}
					}
					used[h.Destination][d.ID] = d.Name
				}
				return nil
			})
			if err != nil {
				writeStoreError(w, err)
				return
			}
		}
		writeJSON(w, 200, map[string]any{
			"items":              items,
			"usage":              used,
			"effective_delivery": effective,
			"events":             model.WebhookEvents,
			"fields":             model.WebhookFields,
			"limit":              opts.MaxDestinationsPerTeam,
			"developer_mode":     false,
			"signing_required":   opts.Required,
			"signing_default":    opts.Required || opts.EnabledByDefault,
			"subscription_limit": min(opts.MaxSubscriptionsPerWorkflow, 20),
		})
		return
	}
	if role != "admin" &&
		!(role == "editor" && r.Method == "POST" && (id == "" || action == "test")) {
		fail(403, "insufficient webhook permissions")
		return
	}
	t, ok := all[id]
	if id != "" && !ok {
		fail(404, "destination unavailable")
		return
	}
	if s.fileStorage == nil || s.fileStorage.vault == nil {
		fail(503, "configure the team secret vault first")
		return
	}
	vault := s.fileStorage.vault
	var shown string
	save := r.Method == "PUT" || id == ""
	if save {
		release, err := s.modules.Projects.BeginConfigurationDelete(ctx)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		defer release()
		var input struct {
			webhooks.Destination
			Import string `json:"signing_key,omitempty"`
		}
		if err := decodeJSON(w, r, &input); err != nil {
			fail(422, "invalid destination")
			return
		}
		if id == "" {
			if len(all) >= opts.MaxDestinationsPerTeam {
				fail(409, "destination limit reached")
				return
			}
			id = "wh_" + uuid.NewString()
		} else if input.Revision != t.Revision {
			fail(409, "destination changed, refresh before editing")
			return
		}
		d := input.Destination
		d.ID = id
		d.Revision = t.Revision
		d.RotatingUntil = t.RotatingUntil
		if d.Signing == nil {
			d.Signing = t.Signing
			if !ok {
				d.Signing = webhooks.DefaultSigning()
			}
		}
		d.Name = strings.TrimSpace(d.Name)
		for k, x := range all {
			if k != id && strings.EqualFold(x.Name, d.Name) {
				fail(409, "destination name already exists")
				return
			}
		}
		if d.Status == "" {
			d.Status = "active"
		}
		// An MCP update can default an omitted status to active. A machine
		// credential cannot supply fresh human verification for this transition.
		if ok && t.Status != "active" && d.Status == "active" &&
			ctx.Value(mcpIdentityKey{}) != nil && stepUpEnabled("webhooks") {
			fail(403, "resume this destination in Studio with MFA")
			return
		}
		if opts.Required && d.Unsigned {
			fail(422, "signing required")
			return
		}
		if err := d.Validate(); err != nil {
			writeError(w, 422, err)
			return
		}
		env, e := s.modules.Projects.Environment(ctx)
		if e != nil {
			writeStoreError(w, e)
			return
		}
		if _, err := definition.ResolveHeaders(d.Headers, map[string]any{"env": env}); err != nil {
			writeError(w, 422, err)
			return
		}
		resolved, err := webhooks.Resolve(d, env)
		if err != nil {
			writeError(w, 422, err)
			return
		}
		if privatehttp.Protected(resolved.TokenURL) {
			fail(422, "OAuth token endpoints must use public HTTPS")
			return
		}
		if !strings.HasPrefix(strings.ToLower(resolved.URL), "https://") {
			fail(422, "webhook delivery requires HTTPS")
			return
		}
		protected := privatehttp.Protected(resolved.URL)
		if protected && role != "admin" {
			fail(403, "only team admins can configure private webhook destinations")
			return
		}
		if protected && !d.HasTokenAuth() {
			fail(422, "private webhooks require bearer, API key or OAuth authentication")
			return
		}
		for _, ref := range d.References() {
			value, e := vault.Resolve(ctx, team, ref.Secret)
			if e != nil || (protected && !privatehttp.ValidToken(value)) {
				fail(422, "team secret unavailable")
				return
			}
		}
		if d.Auth.Username != "" {
			if _, e = vault.Resolve(ctx, team, d.Auth.Username); e != nil {
				fail(422, "username secret unavailable")
				return
			}
		}
		t.Destination = d
		if d.Signing != nil {
			t.Previous = ""
			t.RotatingUntil = 0
		}
		if !d.Unsigned && t.Key == "" {
			shown, err = t.Rotate(vault, team, input.Import, 0)
		}
		if d.Unsigned {
			t.Key = ""
			t.Previous = ""
			t.RotatingUntil = 0
		}
		action = "saved"
	} else if r.Method == "DELETE" {
		release, ok := s.guardConfigurationDelete(w, r, "webhook", id, webhooks.Uses)
		if !ok {
			return
		}
		defer release()
		pending, e := webhooks.Rows(ctx, s.modules, false)
		if e != nil {
			writeStoreError(w, e)
			return
		}
		for _, d := range pending {
			if d.Destination == id && d.Active() {
				fail(409, "destination has active deliveries")
				return
			}
		}
		delete(all, id)
		action = "deleted"
	} else {
		switch action {
		case "rotate":
			shown, err = t.Rotate(
				vault,
				team,
				"",
				time.Duration(opts.RotationGracePeriodHours)*time.Hour,
			)
		case "revoke":
			t.Key = ""
			t.Previous = ""
			t.RotatingUntil = 0
			t.Status = "disabled"
		case "suspend":
			t.Status = "suspended"
		case "resume":
			if !t.Unsigned && t.Key == "" {
				fail(409, "generate a replacement key first")
				return
			}
			t.Status = "active"
		case "test":
			if t.Status != "active" {
				fail(409, "destination inactive")
				return
			}
			s.testDestination(w, r, t, team)
			return
		default:
			fail(404, "unknown destination operation")
			return
		}
	}
	if err != nil {
		writeError(w, 422, err)
		return
	}
	if action != "deleted" {
		t.Revision++
		all[id] = t
	}
	if err = webhooks.Save(ctx, s.modules, all, rev); err != nil {
		fail(409, "destination changed or unavailable")
		return
	}
	s.audit(
		store.AuditEvent{
			Actor:     requestActor(r, "api-user"),
			EventType: "webhook." + action,
			Payload:   map[string]string{"destination_id": id},
		},
	)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"destination": t.Destination, "signing_key": shown})
}

func (s *Server) testDestination(
	w http.ResponseWriter,
	r *http.Request,
	t webhooks.Target,
	team string,
) {
	values, err := s.modules.Projects.Environment(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	m, err := webhooks.Resolve(t.Destination, values)
	if err != nil {
		writeError(w, 422, err)
		return
	}
	t.Headers, err = definition.ResolveHeaders(t.Headers, map[string]any{"env": values})
	if err != nil {
		writeError(w, 422, err)
		return
	}
	m.ID = "test_" + uuid.NewString()
	m.Event = "webhook.test"
	m.Team = team
	m.Delivery = m.ID
	m.Attempt = 1
	m.Body, _ = json.Marshal(
		map[string]any{
			"event_type":     m.Event,
			"event_id":       m.ID,
			"schema_version": "1.0",
			"is_test":        true,
			"occurred_at":    time.Now().UTC(),
		},
	)
	sender := webhooks.Sender{Vault: s.fileStorage.vault}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	s.audit(
		store.AuditEvent{
			Actor:     requestActor(r, "api-user"),
			EventType: "webhook.test",
			Payload:   map[string]string{"destination_id": t.ID},
		},
	)
	writeJSON(w, 200, sender.Send(ctx, t, m))
}
