package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/client"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/debugger"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type debugStart struct {
	debugSnapshot
	Mode        string                    `json:"mode"`
	Breakpoints []string                  `json:"breakpoints"`
	Mocks       map[string]map[string]any `json:"mocks"`
	Fingerprint string                    `json:"fingerprint"`
}

type sessionResponse struct {
	engine.DebugState
	Pending     *debugger.Pending `json:"pending_live,omitempty"`
	Fingerprint string            `json:"fingerprint"`
	Mode        string            `json:"mode"`
}

func liveAdmin(r *http.Request) bool {
	return debugEditor(r) && r.Context().Value(teamRoleKey{}) == "admin" &&
		config.Value(debugger.LiveKey) == "true"
}

func (s *Server) debugCapabilities(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !debugEditor(r) {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	writeJSON(w, 200, map[string]bool{"live_http": liveAdmin(r)})
}

func sessionKey(r *http.Request) string {
	team := r.Header.Get("X-Runloom-Team")
	return "debug-" + digest([]string{team, requestActor(r, "")})[:32] + "-"
}

func (s *Server) debugSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !debugEditor(r) {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	if s.temporal == nil {
		writeError(w, 503, errors.New("debug worker unavailable"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	id := r.PathValue("id")
	if id == "" {
		s.startDebug(w, r)
		return
	}
	var in engine.DebugInput
	if !strings.HasPrefix(id, sessionKey(r)) || len(id) != len(sessionKey(r))+36 {
		writeError(w, 404, store.ErrNotFound)
		return
	}
	snapshot, err := s.temporal.QueryWorkflow(ctx, id, "", engine.DebugSnapshotQuery)
	if err != nil || snapshot.Get(&in) != nil || in.ID != id ||
		in.TeamID != r.Header.Get("X-Runloom-Team") ||
		in.Owner != requestActor(r, "") {
		writeError(w, 404, store.ErrNotFound)
		return
	}
	if !s.debugLease(r, in) {
		writeError(w, 423, store.ErrEditLease)
		return
	}
	if r.Method == http.MethodPost && !s.commandDebug(w, r, in) {
		return
	}
	s.respondDebug(w, r, in)
}

func (s *Server) debugLease(r *http.Request, in engine.DebugInput) bool {
	token := r.Header.Get(editTokenHeader)
	status, err := s.modules.Projects.EditLock(r.Context(), in.Definition.ID)
	return err == nil && token != "" && status.Locked && status.Owner == in.Owner &&
		status.DebugLease == in.LockToken && in.LockToken == store.DebugLeaseID(token)
}

func (s *Server) startDebug(w http.ResponseWriter, r *http.Request) {
	var b debugStart
	if err := decodeStrictJSON(w, r, &b); err != nil {
		writeError(w, 422, err)
		return
	}
	if b.Mode == "" {
		b.Mode = "dry_run"
	}
	if b.Mode != "dry_run" && b.Mode != "mocked" &&
		(b.Mode != "live" && b.Mode != "hybrid" || !liveAdmin(r)) {
		writeError(w, 403, access.ErrForbidden)
		return
	}
	if b.Input == nil {
		b.Input = map[string]any{}
	}
	g := s.inspectDraft(r, b.debugSnapshot, false)
	if !g.valid || len(b.Breakpoints) > 128 ||
		definition.ValidateInput(g.root.InputSchema, b.Input) != nil {
		writeError(w, 422, errors.New("check draft, sample input and breakpoints"))
		return
	}
	if b.Fingerprint != "" && b.Fingerprint != g.Fingerprint ||
		len(b.Mocks) > 0 && (b.Fingerprint == "" || (b.Mode != "mocked" && b.Mode != "hybrid")) {
		writeError(w, 409, errors.New("stale or incompatible debug fixture"))
		return
	}
	in := engine.DebugInput{
		ID:                sessionKey(r) + uuid.NewString(),
		Owner:             requestActor(r, ""),
		EnvironmentDigest: g.environmentDigest,
		OrgID:             s.orgID,
		TeamID: r.Header.Get(
			"X-Runloom-Team",
		),
		Mode:        b.Mode,
		Definition:  g.root,
		Children:    g.children,
		Breakpoints: b.Breakpoints,
		Fingerprint: g.Fingerprint,
		LockToken:   store.DebugLeaseID(r.Header.Get(editTokenHeader)),
	}
	if !s.debugLease(r, in) {
		writeError(w, 423, store.ErrEditLease)
		return
	}
	var err error
	in.Input, err = debugger.Sanitize(b.Input)
	if err != nil {
		writeError(w, 422, err)
		return
	}
	in.Mocks = map[string]map[string]any{}
	for id, mock := range b.Mocks {
		pin, e := debugger.Pin(
			debugger.Binding{
				Owner:       in.Owner,
				Team:        in.TeamID,
				Draft:       in.Definition.ID,
				Occurrence:  id,
				Fingerprint: in.Fingerprint,
			},
			mock,
		)
		if e != nil {
			writeError(w, 422, e)
			return
		}
		in.Mocks[id] = pin.Result
	}
	if err = debugger.PrepareSnapshot(&in); err != nil {
		writeError(w, 422, err)
		return
	}
	raw, err := json.Marshal(in)
	if err != nil || len(raw) > engine.DebugInputLimit {
		writeError(w, 422, errors.New("debug session exceeds 128 KiB"))
		return
	}
	_, err = s.temporal.ExecuteWorkflow(r.Context(), client.StartWorkflowOptions{
		ID: in.ID, TaskQueue: activities.DebugTaskQueue(s.taskQueue),
		WorkflowExecutionTimeout: 65 * time.Minute,
	}, "RunloomDebugWorkflow", in)
	if err != nil {
		writeError(w, 503, errors.New("debug session unavailable"))
		return
	}
	s.audit(
		store.AuditEvent{
			DefinitionID: in.Definition.ID,
			Actor:        in.Owner,
			EventType:    "debug.started",
			Payload:      map[string]any{"session": in.ID, "mode": in.Mode},
		},
	)
	s.respondDebug(w, r, in)
}

func (s *Server) commandDebug(w http.ResponseWriter, r *http.Request, in engine.DebugInput) bool {
	var cmd engine.DebugCommand
	if err := decodeStrictJSON(w, r, &cmd); err != nil {
		writeError(w, 422, err)
		return false
	}
	if cmd.Action == "reconcile" {
		marker, ok := cmd.Value.(string)
		if !liveAdmin(r) || !ok || marker == "" || (in.Mode != "hybrid" && in.Mode != "live") {
			writeError(w, 403, access.ErrForbidden)
			return false
		}
		if err := debugger.Reconcile(
			r.Context(),
			s.modules.DebugEffects(),
			in.Definition.ID,
			marker,
			time.Now(),
		); err != nil {
			writeError(w, 409, errors.New("refresh the pending action or wait two minutes"))
			return false
		}
		s.audit(
			store.AuditEvent{
				DefinitionID: in.Definition.ID,
				Actor:        in.Owner,
				EventType:    "debug.reconciled",
				Payload:      map[string]string{"marker": marker},
			},
		)
		return true
	}
	if cmd.Action != "stop" {
		env, credentials, err := s.modules.Projects.EnvironmentSettings(r.Context())
		if err != nil || debugger.EnvironmentDigest(env, credentials) != in.EnvironmentDigest {
			writeError(w, 409, errors.New("team variables changed, start a new debug session"))
			return false
		}
	}
	if cmd.Action == "authorize" {
		consent, ok := cmd.Value.(map[string]any)
		method, hasMethod := consent["method"].(string)
		url, hasURL := consent["url"].(string)
		if !liveAdmin(r) || !ok || !hasMethod || !hasURL || consent["confirm"] != true ||
			len(consent) != 3 {
			writeError(w, 403, access.ErrForbidden)
			return false
		}
		grant, err := debugger.GrantEffect(
			in,
			cmd.Occurrence,
			cmd.ExpectedRevision,
			method,
			url,
			time.Now(),
		)
		if err != nil {
			writeError(w, 403, err)
			return false
		}
		// The workflow update compares the revision and occurrence atomically.
		cmd.Value = grant
	} else if cmd.Value != nil {
		safe, err := debugger.Sanitize(map[string]any{"value": cmd.Value})
		if err != nil {
			writeError(w, 422, err)
			return false
		}
		cmd.Value = safe["value"]
	}
	raw, err := json.Marshal(cmd)
	if err != nil || len(raw) > engine.DebugValueLimit || cmd.CommandID == "" ||
		len(cmd.CommandID) > 128 {
		writeError(w, 422, errors.New("invalid debug command or size exceeds 16 KiB"))
		return false
	}
	handle, err := s.temporal.UpdateWorkflow(r.Context(), client.UpdateWorkflowOptions{
		WorkflowID: in.ID, UpdateID: cmd.CommandID, UpdateName: engine.DebugUpdate,
		WaitForStage: client.WorkflowUpdateStageCompleted, Args: []any{cmd},
	})
	var receipt engine.DebugReceipt
	if err != nil || handle.Get(r.Context(), &receipt) != nil {
		writeError(w, 503, errors.New("read session state before issuing another command"))
		return false
	}
	if receipt.Error != "" {
		writeError(w, 409, errors.New("command unavailable or stale, refresh the session"))
		return false
	}
	s.audit(
		store.AuditEvent{
			DefinitionID: in.Definition.ID,
			Actor:        in.Owner,
			EventType:    "debug.command",
			Payload: map[string]any{
				"session":    in.ID,
				"action":     cmd.Action,
				"occurrence": cmd.Occurrence,
				"revision":   receipt.Revision,
			},
		},
	)
	return true
}

func (s *Server) respondDebug(w http.ResponseWriter, r *http.Request, in engine.DebugInput) {
	state, err := s.temporal.QueryWorkflow(r.Context(), in.ID, "", engine.DebugQuery)
	out := sessionResponse{Mode: in.Mode, Fingerprint: in.Fingerprint}
	if err != nil || state.Get(&out.DebugState) != nil {
		writeError(w, 503, errors.New("session temporarily unavailable"))
		return
	}
	if liveAdmin(r) && (in.Mode == "hybrid" || in.Mode == "live") {
		out.Pending, err = debugger.PendingEffect(
			r.Context(),
			s.modules.DebugEffects(),
			in.Definition.ID,
		)
		if err != nil {
			writeError(w, 503, errors.New("cannot check pending live actions"))
			return
		}
	}
	writeJSON(w, 200, out)
}
