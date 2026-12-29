package engine

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/model"
)

// Temporal names and payload limits shared by the debugger API and worker.
const (
	DebugUpdate        = "debug_command"
	DebugSnapshotQuery = "debug_snapshot"
	DebugQuery         = "debug_state"
	DebugActivity      = "runloom.debug.evaluate"
	DebugInputLimit    = 128 << 10
	DebugValueLimit    = 16 << 10
)

// DebugInput and every activity and update payload are recorded by Temporal.
// Callers must submit sanitized snapshots and opaque references only.
type DebugInput struct {
	ID                string
	OrgID             string
	TeamID            string
	Owner             string
	Mode              string
	Definition        model.Definition
	Children          map[string]model.Definition
	Input             map[string]any
	Breakpoints       []string
	Mocks             map[string]map[string]any
	Fingerprint       string
	LockToken         string
	EnvironmentDigest string   `json:",omitempty"`
	LiveTargets       []string `json:",omitempty"`
}

// DebugCommand targets the occurrence observed at ExpectedRevision.
type DebugCommand struct {
	CommandID        string `json:"command_id"`
	ExpectedRevision int    `json:"expected_revision"`
	Occurrence       string `json:"occurrence"`
	Action           string `json:"action"`
	Value            any    `json:"value,omitempty"`
}

// DebugReceipt acknowledges a command independently of its eventual outcome.
type DebugReceipt struct {
	CommandID string `json:"command_id"`
	Revision  int    `json:"revision"`
	Error     string `json:"error,omitempty"`
}

// DebugState is the safe, read-only session view returned to the builder.
type DebugState struct {
	ID          string            `json:"id"`
	Status      string            `json:"status"`
	Error       string            `json:"error,omitempty"`
	Current     string            `json:"current"`
	CurrentNode string            `json:"current_node"`
	Revision    int               `json:"revision"`
	History     []DebugOccurrence `json:"history"`
	Ready       []DebugOccurrence `json:"ready"`
	WaitingFor  string            `json:"waiting_for,omitempty"`
	Breakpoints []string          `json:"breakpoints"`
}

// DebugOccurrence identifies a particular step attempt within a session.
type DebugOccurrence struct {
	ID        string         `json:"id"`
	NodeID    string         `json:"node_id"`
	Path      string         `json:"path"`
	Type      string         `json:"type"`
	Attempt   int            `json:"attempt"`
	Status    string         `json:"status"`
	Error     string         `json:"error,omitempty"`
	Origin    string         `json:"origin,omitempty"`
	Preview   map[string]any `json:"preview,omitempty"`
	Result    map[string]any `json:"result,omitempty"`
	Override  map[string]any `json:"override,omitempty"`
	Retryable bool           `json:"retryable,omitempty"`
	Stale     bool           `json:"stale,omitempty"`
}

// DebugEval is the input for one isolated worker evaluation.
type DebugEval struct {
	Session       DebugInput
	Step          model.Step
	Occurrence    string
	Values        map[string]any
	Mock          map[string]any
	Authorization string
	Revision      int `json:",omitempty"`
}

// DebugEvaluation carries the safe preview, result and optional downstream value.
type DebugEvaluation struct {
	Preview   map[string]any
	Result    map[string]any
	Error     string
	Origin    string
	Status    string
	Retryable bool
	Output    any
}

type debugCursor struct {
	group  *debugGroup
	branch string
	end    any
	steps  []model.Step
	index  int
	path   string
	values definition.Context
	next   DebugOccurrence
}

type debugSession struct {
	nested    bool
	ready     []*debugCursor
	input     DebugInput
	state     DebugState
	cursor    *debugCursor
	attempts  map[string]int
	receipts  map[string]DebugReceipt
	pending   *DebugCommand
	cancel    workflow.CancelFunc
	deadline  time.Time
	remaining int
}

// RunloomDebugWorkflow never enters the production run path. Updates acknowledge
// a command without waiting for provider I/O, so Stop can cancel an active step.
func RunloomDebugWorkflow(ctx workflow.Context, in DebugInput) (DebugState, error) {
	if in.ID == "" || len(in.Definition.Steps) == 0 || !debugBounded(in, DebugInputLimit) {
		return DebugState{}, temporal.NewNonRetryableApplicationError(
			"Invalid debug snapshot",
			"InvalidDebugInput",
			nil,
		)
	}
	s := &debugSession{
		input: in,
		state: DebugState{
			ID:          in.ID,
			Revision:    1,
			History:     []DebugOccurrence{},
			Breakpoints: append([]string{}, in.Breakpoints...),
		},
		cursor: &debugCursor{
			steps:  in.Definition.Steps,
			path:   in.ID,
			values: definition.Context{Input: in.Input, Steps: map[string]any{}},
		},
		attempts:  map[string]int{},
		receipts:  map[string]DebugReceipt{},
		deadline:  workflow.Now(ctx).Add(time.Hour),
		remaining: 16 << 20,
	}
	// Earlier sessions dispatched every step to one evaluation activity.
	// Preserve those command sequences when a worker upgrades mid-session.
	s.nested = workflow.GetVersion(
		ctx,
		"debug-paths",
		workflow.DefaultVersion,
		1,
	) != workflow.DefaultVersion
	s.ready = []*debugCursor{s.cursor}
	s.pause()
	if err := workflow.SetQueryHandler(
		ctx,
		DebugQuery,
		func() (DebugState, error) { return s.state, nil },
	); err != nil {
		return DebugState{}, err
	}
	if err := workflow.SetQueryHandler(
		ctx,
		DebugSnapshotQuery,
		func() (DebugInput, error) { return in, nil },
	); err != nil {
		return DebugState{}, err
	}
	if err := workflow.SetUpdateHandler(ctx, DebugUpdate, s.accept); err != nil {
		return DebugState{}, err
	}
	for !s.terminal() {
		timeout := min(15*time.Minute, s.deadline.Sub(workflow.Now(ctx)))
		ok, err := workflow.AwaitWithTimeout(
			ctx,
			timeout,
			func() bool { return s.pending != nil || s.terminal() },
		)
		if err != nil {
			return DebugState{}, err
		}
		if s.terminal() {
			break
		}
		if !ok || !workflow.Now(ctx).Before(s.deadline) {
			s.finish("expired", "session_timeout")
			break
		}
		command := *s.pending
		s.pending = nil
		active, cancel := workflow.WithCancel(ctx)
		s.cancel = cancel
		s.advance(active, command)
		cancel()
		s.cancel = nil
		s.state.Revision++
	}
	return s.state, nil
}

func (s *debugSession) terminal() bool {
	switch s.state.Status {
	case "stopped", "completed", "expired":
		return true
	}
	return false
}

func (s *debugSession) finish(status, reason string) {
	s.state.Status, s.state.Error = status, reason
	s.state.Current, s.state.CurrentNode, s.state.WaitingFor = "", "", ""
	s.state.Ready = []DebugOccurrence{}
}

func (s *debugSession) pause() {
	s.prepare(s.cursor)
	s.selectCursor(s.cursor)
}

func (s *debugSession) selectCursor(c *debugCursor) {
	s.cursor = c
	s.state.Current, s.state.CurrentNode = c.next.ID, c.next.NodeID
	s.state.Status, s.state.Error, s.state.WaitingFor = "paused", "", ""
	s.state.Ready = []DebugOccurrence{}
	for _, r := range s.ready {
		s.state.Ready = append(s.state.Ready, r.next)
	}
}

func (s *debugSession) prepare(c *debugCursor) {
	step := c.steps[c.index]
	path := c.path + "/" + step.ID
	s.attempts[path]++
	attempt := s.attempts[path]
	c.next = DebugOccurrence{
		ID:      fmt.Sprintf("%s#%d", path, attempt),
		Path:    path,
		NodeID:  step.ID,
		Type:    step.Type,
		Attempt: attempt,
		Status:  "pending",
	}
}

func (s *debugSession) accept(_ workflow.Context, c DebugCommand) (DebugReceipt, error) {
	if old, ok := s.receipts[c.CommandID]; ok {
		return old, nil
	}
	r := DebugReceipt{CommandID: c.CommandID, Revision: s.state.Revision}
	switch {
	case len(s.receipts) >= 256:
		r.Error = "session_limit"
		if !s.terminal() {
			s.finish("expired", r.Error)
			if s.cancel != nil {
				s.cancel()
			}
		}
		return r, nil
	case c.ExpectedRevision != s.state.Revision:
		r.Error = "conflict"
	case c.CommandID == "" || len(c.CommandID) > 128 || s.terminal() ||
		!debugBounded(c, DebugValueLimit) || !s.schedule(c):
		r.Error = "invalid_command"
	default:
		s.state.Revision++
		r.Revision = s.state.Revision
	}
	s.receipts[c.CommandID] = r
	return r, nil
}

func (s *debugSession) schedule(c DebugCommand) bool {
	if c.Action == "stop" {
		s.finish("stopped", "")
		if s.cancel != nil {
			s.cancel()
		}
		return true
	}
	if s.state.Status == "running" || s.state.Status == "uncertain" {
		return false
	}
	value, hasValue := c.Value.(map[string]any)
	switch c.Action {
	case "breakpoints":
		var ids []string
		data, err := json.Marshal(c.Value)
		if err != nil || json.Unmarshal(data, &ids) != nil || ids == nil || len(ids) > 128 {
			return false
		}
		s.state.Breakpoints = ids
		return true
	case "override":
		return hasValue && s.override(c.Occurrence, value)
	}
	target := s.cursor
	if c.Occurrence != s.state.Current {
		if s.state.Status != "paused" || (c.Action != "step_into" && c.Action != "step_over") {
			return false
		}
		idx := slices.IndexFunc(
			s.ready,
			func(r *debugCursor) bool { return r.next.ID == c.Occurrence },
		)
		if idx < 0 {
			return false
		}
		target = s.ready[idx]
	}
	switch c.Action {
	case "step_over", "step_into", "continue":
		if s.state.Status != "paused" {
			return false
		}
	case "provide":
		if s.state.Status != "waiting" || !hasValue || !validDebugEvent(s.state.WaitingFor, value) {
			return false
		}
	case "retry":
		if s.state.Status != "failed" || !s.cursor.next.Retryable {
			return false
		}
		s.pause()
	case "mock", "authorize":
		if s.boundary(target.next.Type) {
			return false
		}
		if s.state.Status != "paused" && s.state.Status != "blocked" {
			return false
		}
		token, isString := c.Value.(string)
		if c.Action == "mock" && !hasValue ||
			c.Action == "authorize" && (!isString || token == "") {
			return false
		}
	default:
		return false
	}
	s.selectCursor(target)
	s.pending = &c
	s.state.Status, s.state.Error = "running", ""
	return true
}

// Rewind only a simulated, linear checkpoint. Never schedule completed live
// work a second time. Retain the original inspection result alongside edits.
func (s *debugSession) override(id string, value map[string]any) bool {
	if s.state.Status != "paused" || s.cursor.group != nil {
		return false
	}
	history := s.state.History
	for i := len(history) - 1; i >= 0; i-- {
		h := &history[i]
		if h.Stale {
			continue
		}
		if h.Origin == "live" || s.boundary(h.Type) {
			return false
		}
		if h.ID != id {
			continue
		}
		if h.Status != "completed" {
			return false
		}
		c := s.cursor
		index := slices.IndexFunc(
			c.steps,
			func(step model.Step) bool { return step.ID == h.NodeID },
		)
		if index < 0 || index >= c.index || h.Path != c.path+"/"+h.NodeID {
			return false
		}
		h.Override = value
		for j := i + 1; j < len(history); j++ {
			history[j].Stale = true
			delete(c.values.Steps, history[j].NodeID)
		}
		c.values.Steps[h.NodeID] = map[string]any{"output": value}
		c.index = index + 1
		s.pause()
		return true
	}
	return false
}

func (s *debugSession) dispatch(ctx workflow.Context, e DebugEval) func() DebugEvaluation {
	budget := s.deadline.Sub(workflow.Now(ctx))
	data, err := json.Marshal(e)
	s.remaining -= len(data)
	if budget <= 0 || s.remaining < 0 || len(s.state.History) >= 128 || err != nil {
		s.finish("expired", "session_limit")
		return func() DebugEvaluation {
			return DebugEvaluation{Status: "blocked", Error: "session_limit"}
		}
	}
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		ScheduleToCloseTimeout: min(time.Minute, budget),
		RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: 1},
	})
	future := workflow.ExecuteActivity(ctx, DebugActivity, e)
	return func() DebugEvaluation {
		var result DebugEvaluation
		err := future.Get(ctx, &result)
		if err != nil || !debugBounded(result, DebugValueLimit) {
			if e.Authorization != "" {
				return DebugEvaluation{Status: "uncertain", Error: "outcome_unknown"}
			}
			return DebugEvaluation{
				Status:    "failed",
				Error:     "evaluation_unavailable",
				Retryable: err != nil,
			}
		}
		if result.Status == "" && result.Error == "" {
			result.Status = "completed"
		}
		switch result.Status {
		case "completed", "blocked", "uncertain", "failed":
		default:
			result.Status = "failed"
		}
		if result.Error != "" && result.Status == "completed" {
			result.Status = "failed"
		}
		return result
	}
}

func (s *debugSession) record(h DebugOccurrence, out DebugEvaluation) {
	h.Status, h.Error, h.Origin = out.Status, out.Error, out.Origin
	h.Preview, h.Result = out.Preview, out.Result
	h.Retryable = out.Retryable && out.Status == "failed" && out.Origin != "live"
	history := s.state.History
	index := slices.IndexFunc(history, func(entry DebugOccurrence) bool { return entry.ID == h.ID })
	if index >= 0 {
		history[index] = h
	} else {
		index = len(history)
		s.state.History = append(s.state.History, h)
	}
	if !debugBounded(s.state, 512<<10) {
		h.Preview, h.Result = nil, nil
		h.Error = "inspection_limit"
		s.state.History[index] = h
		s.finish("expired", "inspection_limit")
	}
}

func debugBounded(value any, limit int) bool {
	data, err := json.Marshal(value)
	return err == nil && len(data) <= limit
}
