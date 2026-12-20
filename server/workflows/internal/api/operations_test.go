package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	common "go.temporal.io/api/common/v1"
	enum "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type recoveryClient struct {
	*executionClient
	input   model.RunInput
	expired bool
}

func (c *recoveryClient) GetWorkflowHistory(
	_ context.Context,
	id, rid string,
	_ bool,
	filter enum.HistoryEventFilterType,
) client.HistoryEventIterator {
	if c.expired || filter == enum.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT {
		return &closeHistory{}
	}
	raw, _ := converter.GetDefaultDataConverter().ToPayloads(c.input)
	return &closeHistory{
		&history.HistoryEvent{
			Attributes: &history.HistoryEvent_WorkflowExecutionStartedEventAttributes{
				WorkflowExecutionStartedEventAttributes: &history.
					WorkflowExecutionStartedEventAttributes{
					WorkflowType: &common.WorkflowType{Name: "RunloomWorkflow"},
					Input:        raw,
				},
			},
		},
	}
}

func recoveryFixture(t *testing.T) (*consumerFixture, *recoveryClient, tenantServer) {
	t.Helper()
	c := &recoveryClient{
		executionClient: &executionClient{
			runs: map[string]enum.WorkflowExecutionStatus{
				"source": enum.WORKFLOW_EXECUTION_STATUS_FAILED,
			},
		},
	}
	f := newConsumerFixtureClient(t, c, "queue")
	tenant, e := f.g.tenant(t.Context(), f.team)
	require.NoError(t, e)
	v := 1
	d, e := tenant.backend.Get("main", &v)
	require.NoError(t, e)
	c.input = model.RunInput{
		Definition: d,
		Source:     "manual",
		TeamID:     f.team,
		Input:      map[string]any{"name": "hidden-input"},
	}
	secret := "private error"
	_, e = tenant.backend.RecordRunStart(
		store.RunRecord{
			WorkflowID:        "source",
			TemporalRunID:     documentedRun{}.GetRunID(),
			DefinitionID:      "main",
			DefinitionVersion: 1,
			TriggerType:       "manual",
			Input:             c.input.Input,
			TemporalStatus:    "failed",
			State: &model.RunState{
				Error:       &secret,
				CurrentStep: &model.CurrentStep{ID: "echo"},
			},
		},
	)
	require.NoError(t, e)
	return f, c, tenant
}

func TestOperationsGrantsAndPreview(t *testing.T) {
	f, c, tenant := recoveryFixture(t)
	ctx := t.Context()
	admin := f.g.Verifier.(testVerifier)["admin"]
	u := access.User{ID: "operator", Email: "operator@example.test"}
	f.g.Verifier.(testVerifier)["operator"] = u
	_, err := f.directory.Bind(ctx, u)
	require.NoError(t, err)
	require.NoError(t, f.directory.SetMember(ctx, admin, f.org, "", u.Email, "member", false))
	require.NoError(t, f.directory.SetMember(ctx, admin, f.org, f.team, u.Email, "viewer", false))
	p := recoveryPolicy{Enabled: true, Days: 7, Max: 3, Operators: []string{"operator"}}
	transferCall(t, f, "operator", f.team, "GET", "operations", nil, 403, nil)
	transferCall(t, f, "admin", "other", "GET", "operations", nil, 403, nil)
	b := recoveryRequest{Method: "restart"}
	transferCall(t, f, "admin", f.team, "POST", "operations/source/preview", b, 409, nil)
	transferCall(t, f, "admin", f.team, "POST", "operations/source/policy", p, 200, &p)
	transferCall(t, f, "operator", f.team, "POST", "operations/source/policy", p, 403, nil)
	transferCall(t, f, "operator", f.team, "POST", "runs", nil, 403, nil)
	transferCall(
		t,
		f,
		"operator",
		f.team,
		"POST",
		"operations/source/preview",
		recoveryRequest{Method: "correct", Input: map[string]any{"name": "new"}},
		403,
		nil,
	)
	transferCall(
		t,
		f,
		"operator",
		f.team,
		"POST",
		"operations/source/preview",
		map[string]any{"method": "restart", "input": map[string]any{}},
		422,
		nil,
	)
	var raw json.RawMessage
	transferCall(t, f, "operator", f.team, "GET", "operations/source", nil, 200, &raw)
	for _, private := range []string{"hidden-input", "private error", "operator@example.test"} {
		require.NotContains(t, string(raw), private)
	}
	c.expired = true
	transferCall(t, f, "operator", f.team, "POST", "operations/source/preview", b, 409, nil)
	c.expired = false
	transferCall(t, f, "operator", f.team, "POST", "operations/source/preview", b, 200, &b)
	transferCall(t, f, "operator", f.team, "POST", "operations/source/confirm", b, 422, nil)
	b.Reason = "Restore computation"
	transferCall(t, f, "admin", f.team, "POST", "operations/source/confirm", b, 409, nil)
	p.Operators = nil
	transferCall(t, f, "admin", f.team, "POST", "operations/source/policy", p, 200, nil)
	transferCall(t, f, "operator", f.team, "POST", "operations/source/confirm", b, 404, nil)
	transferCall(
		t,
		f,
		"admin",
		f.team,
		"POST",
		"operations/source/preview",
		recoveryRequest{Method: "restart"},
		200,
		&b,
	)
	require.NoError(t, tenant.backend.RetirePublished(ctx, "main", 1))
	transferCall(t, f, "admin", f.team, "POST", "operations/source/confirm", b, 409, nil)
	require.Zero(t, c.starts)
}

func TestOperationsConcurrentLostReplyAndManualResolution(t *testing.T) {
	f, c, tenant := recoveryFixture(t)
	c.lostResponse = true
	transferCall(
		t,
		f,
		"admin",
		f.team,
		"POST",
		"operations/source/policy",
		recoveryPolicy{Enabled: true, Max: 3, Days: 7},
		200,
		nil,
	)
	var requests [2]recoveryRequest
	for i := range requests {
		transferCall(
			t,
			f,
			"admin",
			f.team,
			"POST",
			"operations/source/preview",
			recoveryRequest{Method: "restart"},
			200,
			&requests[i],
		)
		requests[i].Reason = "Infrastructure restored"
	}
	var wg sync.WaitGroup
	results := make(chan *httptest.ResponseRecorder, 2)
	for _, b := range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			raw, _ := json.Marshal(b)
			r := httptest.NewRequest(
				"POST",
				"/api/v1/studio/operations/source/confirm",
				bytes.NewReader(raw),
			)
			r.Header.Set("Authorization", "Bearer admin")
			r.Header.Set("X-Runloom-Team", f.team)
			w := httptest.NewRecorder()
			f.g.ServeHTTP(w, r)
			results <- w
		}()
	}
	wg.Wait()
	close(results)
	var a recoveryAttempt
	for w := range results {
		if w.Code == 202 {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &a))
		} else {
			require.Equal(t, 409, w.Code, w.Body.String())
		}
	}
	require.Equal(t, 1, c.starts)
	require.Equal(t, "running", a.Status)
	require.NotEmpty(t, a.Run)
	b := requests[0]
	b.Preview = a.ID
	transferCall(t, f, "admin", f.team, "POST", "operations/source/confirm", b, 200, nil)
	b.Reason = "Different reason"
	transferCall(t, f, "admin", f.team, "POST", "operations/source/confirm", b, 409, nil)
	require.Equal(t, 1, c.starts)
	_, err := tenant.backend.UpdateRun(a.Workflow, "failed", nil)
	require.NoError(t, err)
	var detail failureDetail
	transferCall(t, f, "admin", f.team, "GET", "operations/"+a.Workflow, nil, 200, &detail)
	require.Equal(t, "source", detail.ID)
	require.Equal(t, "unresolved", detail.Status)
	require.Equal(t, "failed", detail.History[0].Status)
	b = recoveryRequest{Reason: "Confirmed the outcome externally"}
	transferCall(
		t,
		f,
		"admin",
		f.team,
		"POST",
		"operations/source/preview",
		recoveryRequest{Method: "resolve"},
		200,
		&b,
	)
	transferCall(t, f, "admin", f.team, "POST", "operations/source/confirm", b, 422, nil)
	b.Evidence = "receipt-42"
	transferCall(t, f, "admin", f.team, "POST", "operations/source/confirm", b, 200, nil)
	var queue struct {
		Items []failureItem `json:"items"`
	}
	transferCall(t, f, "admin", f.team, "GET", "operations", nil, 200, &queue)
	require.Len(t, queue.Items, 1)
	require.Equal(t, "manual", queue.Items[0].Status)
	original, _ := tenant.backend.GetRun("source")
	require.Equal(t, "failed", original.TemporalStatus)
}

func TestOperationsReconcileDurableReservation(t *testing.T) {
	for _, found := range []bool{true, false} {
		_, c, tenant := recoveryFixture(t)
		ctx := t.Context()
		s := tenant.server
		source, err := tenant.backend.GetRun("source")
		require.NoError(t, err)
		a := recoveryAttempt{
			ID:          "attempt",
			Original:    source.WorkflowID,
			OriginalRun: source.TemporalRunID,
			Definition:  "main",
			Version:     1,
			Workflow:    "recovery-123",
			Status:      "dispatching",
			Created:     time.Now().Add(-5 * time.Minute),
		}
		j, rev, err := s.readJournal(ctx)
		require.NoError(t, err)
		j.Actions[a.ID] = a
		j.Links[a.Workflow] = a.ID
		j.Chains[chainKey(source)] = []string{a.ID}
		require.NoError(t, s.saveJournal(ctx, j, rev))
		want := "not_started"
		if found {
			c.mu.Lock()
			c.runs[a.Workflow] = enum.WORKFLOW_EXECUTION_STATUS_RUNNING
			c.mu.Unlock()
			want = "running"
		}
		fresh := &Server{modules: s.modules, temporal: c}
		fresh.reconcileOperations(ctx)
		fresh.reconcileOperations(ctx)
		after, _, err := fresh.readJournal(ctx)
		require.NoError(t, err)
		require.Equal(t, want, after.latest(source).Status)
		require.Zero(t, c.starts)
		if found {
			rec, err := tenant.backend.GetRun(a.Workflow)
			require.NoError(t, err)
			require.Equal(t, after.latest(source).Run, rec.TemporalRunID)
			require.Equal(t, "recovery", rec.TriggerType)
		}
	}
}

func TestOperationsCorrectedInput(t *testing.T) {
	f, c, tenant := recoveryFixture(t)
	const path = "operations/source/"
	call := func(action string, body any, status int, result any) {
		t.Helper()
		transferCall(t, f, "admin", f.team, "POST", path+action, body, status, result)
	}
	b := recoveryRequest{
		Method: "correct",
		Input:  map[string]any{"name": "private-value", "private-field": false},
	}
	call("preview", b, 409, nil)
	call("policy", recoveryPolicy{Max: 3, Days: 7, Correct: true}, 200, nil)
	call("preview", recoveryRequest{Method: "correct"}, 422, nil)
	call("preview", recoveryRequest{Method: "correct", Input: c.input.Input}, 422, nil)
	call(
		"preview",
		recoveryRequest{Method: "correct", Input: map[string]any{"invalid": true}},
		422,
		nil,
	)
	call("preview", recoveryRequest{Method: "restart", Input: b.Input}, 422, nil)
	var raw json.RawMessage
	call("preview", b, 200, &raw)
	require.NotContains(t, string(raw), "private-value")
	require.NotContains(t, string(raw), "private-field")
	require.Contains(t, string(raw), `"changed":1`)
	require.Contains(t, string(raw), `"added":1`)
	require.NoError(t, json.Unmarshal(raw, &b))
	b.Reason = "Corrected field"
	other := b
	other.Input = map[string]any{"name": "something else"}
	call("confirm", other, 409, nil)
	require.Zero(t, c.starts)
	c.lostResponse = true
	call("confirm", b, 202, nil)
	// The stub initially supplies the original history. Do not project wrong input.
	_, err := tenant.backend.GetRun(c.options.ID)
	require.Error(t, err)
	c.input.Input = b.Input
	c.input.Source = "recovery"
	tenant.server.reconcileOperations(t.Context())
	run, err := tenant.backend.GetRun(c.options.ID)
	require.NoError(t, err)
	require.Equal(t, b.Input, run.Input)
	original, err := tenant.backend.GetRun("source")
	require.NoError(t, err)
	require.Equal(t, "hidden-input", original.Input["name"])
	call("confirm", b, 200, nil)
	call("confirm", other, 409, nil)
	require.Equal(t, 1, c.starts)
	j, _, err := tenant.server.readJournal(t.Context())
	require.NoError(t, err)
	journal, _ := json.Marshal(j)
	require.NotContains(t, string(journal), "private-value")
	require.NotContains(t, string(journal), "private-field")
}

func TestOperationsBulkPolicyAndOverlap(t *testing.T) {
	f, c, _ := recoveryFixture(t)
	const path = "operations/source/"
	call := func(action string, body any, status int, result any) {
		t.Helper()
		transferCall(t, f, "admin", f.team, "POST", path+action, body, status, result)
	}
	p := recoveryPolicy{Max: 3, Days: 7, Enabled: true}
	call("policy", p, 200, &p)
	request := recoveryRequest{Method: "restart", Batch: uuid.NewString()}
	call("preview", request, 403, nil)
	p.Bulk = true
	call("policy", p, 200, &p)
	call("preview", request, 200, &request)
	request.Reason = "Service restored"
	single := recoveryRequest{Method: "restart"}
	call("preview", single, 200, &single)
	single.Reason = request.Reason
	forged := request
	forged.Batch = uuid.NewString()
	call("confirm", forged, 409, nil)
	var attempt recoveryAttempt
	call("confirm", request, 202, &attempt)
	require.Equal(t, request.Batch, attempt.Batch)
	call("confirm", single, 409, nil)
	call("confirm", request, 200, nil)
	call("confirm", forged, 409, nil)
	require.Equal(t, 1, c.starts)
}

func TestOperationsUnsafePaths(t *testing.T) {
	for _, kind := range []string{
		"http",
		"approval",
		"guard",
		"foreach",
		"parallel",
		"repeat",
		"subworkflow",
		"callback",
		"signal",
		"database",
		"email",
		"future",
	} {
		require.NotEmpty(
			t,
			recoveryEffects(model.Definition{Steps: []model.Step{{ID: "effect", Type: kind}}}),
			kind,
		)
	}
	for _, status := range []string{"running", "terminated", "cancelled", "completed", "paused"} {
		require.False(
			t,
			originalFailure(store.RunRecord{TemporalStatus: status, DefinitionVersion: 1}),
		)
	}
}

// Run against an isolated Temporal server. The HTTP activity records acceptance
// before reporting a timeout. A recovery must never submit it a second time.
func TestOperationsLive(t *testing.T) {
	addr := os.Getenv("RUNLOOM_REVIEW_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("requires disposable Temporal")
	}
	c, e := client.Dial(client.Options{HostPort: addr})
	require.NoError(t, e)
	defer c.Close()
	queue := "operations-" + uuid.NewString()
	f := newConsumerFixtureClient(t, c, queue)
	tenant, e := f.g.tenant(t.Context(), f.team)
	require.NoError(t, e)
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(engine.RunloomWorkflow)
	w.RegisterWorkflow(engine.RunloomRetryWorkflow)
	var echoes, payments atomic.Int32
	w.RegisterActivityWithOptions(func(context.Context, map[string]any) (map[string]any, error) {
		if echoes.Add(1)%2 == 1 {
			return nil, temporal.NewNonRetryableApplicationError(
				"temporary failure",
				"Synthetic",
				errors.New("private"),
			)
		}
		return map[string]any{"ok": true}, nil
	}, activity.RegisterOptions{Name: "runloom.echo"})
	var charges, mails atomic.Int32
	w.RegisterActivityWithOptions(
		func(_ context.Context, req model.EmailActivityInput) (map[string]any, error) {
			if req.Message.Text != "receipt-42" {
				return nil, temporal.NewNonRetryableApplicationError("lost output", "Invalid", nil)
			}
			if mails.Add(1) == 1 {
				return nil, temporal.NewNonRetryableApplicationError(
					"no data",
					"EmailError",
					nil,
					"rejected-before-data",
				)
			}
			return map[string]any{"accepted": true}, nil
		},
		activity.RegisterOptions{Name: "runloom.internal.email"},
	)
	w.RegisterActivityWithOptions(
		func(ctx context.Context, in model.HTTPActivityInput) (map[string]any, error) {
			if in.Request.URL == "https://payments.example.org/invoice" {
				charges.Add(1)
				return map[string]any{"status_code": 200, "body": "receipt-42"}, nil
			}
			payments.Add(1)
			return nil, temporal.NewNonRetryableApplicationError(
				"accepted before timeout",
				"HTTP_RESPONSE_TIMEOUT",
				nil,
			)
		},
		activity.RegisterOptions{Name: "runloom.internal.http"},
	)
	require.NoError(t, w.Start())
	defer w.Stop()
	_, e = tenant.backend.SaveDraft(
		model.Definition{
			SchemaVersion: "1.0",
			ID:            "payment",
			Name:          "Charge",
			Kind:          "main",
			Steps: []model.Step{
				{
					ID:   "charge",
					Type: "http",
					HTTP: &model.HTTPRequest{
						URL:    "https://payments.example.org/charge",
						Method: "POST",
					},
				},
			},
		},
	)
	require.NoError(t, e)
	_, e = tenant.backend.Publish("payment")
	require.NoError(t, e)
	wait := func(id, status string) {
		require.Eventually(
			t,
			func() bool {
				run, e := tenant.backend.GetRun(id)
				return e == nil && run.TemporalStatus == status
			},
			22*time.Second,
			200*time.Millisecond,
		)
	}
	_, e = tenant.backend.SaveDraft(
		model.Definition{
			SchemaVersion: "1.0",
			ID:            "invoice",
			Name:          "Invoice",
			Kind:          "main",
			Steps: []model.Step{
				{
					ID:   "charge",
					Type: "http",
					HTTP: &model.HTTPRequest{
						URL:    "https://payments.example.org/invoice",
						Method: "POST",
					},
				},
				{
					ID:   "receipt",
					Type: "email",
					Email: &model.EmailMessage{
						To:      []string{"billing@example.org"},
						Subject: "Invoice",
						Text:    "${steps.charge.output.body}",
					},
				},
			},
		},
	)
	require.NoError(t, e)
	_, e = tenant.backend.Publish("invoice")
	require.NoError(t, e)
	for _, def := range []string{"main", "payment", "invoice", "correct"} {
		correct := def == "correct"
		if correct {
			def = "main"
		}
		var start struct {
			ID string `json:"workflow_id"`
		}
		transferCall(
			t,
			f,
			"admin",
			f.team,
			"POST",
			"runs",
			map[string]any{"definition_id": def, "input": map[string]any{"name": "Synthetic"}},
			201,
			&start,
		)
		wait(start.ID, "failed")
		path := "operations/" + start.ID
		transferCall(
			t,
			f,
			"admin",
			f.team,
			"POST",
			path+"/policy",
			recoveryPolicy{
				Revision: map[bool]int{true: 1}[correct],
				Correct:  true,
				Retry:    true,
				Enabled:  true,
				Max:      3,
				Days:     7,
			},
			200,
			nil,
		)
		b := recoveryRequest{Method: "restart"}
		if correct {
			b.Method = "correct"
			b.Input = map[string]any{"name": "Fixed"}
		}
		if def == "invoice" {
			b.Method = "retry"
		}
		if def == "payment" {
			transferCall(
				t,
				f,
				"admin",
				f.team,
				"POST",
				path+"/preview",
				recoveryRequest{Method: "retry"},
				409,
				nil,
			)
			transferCall(t, f, "admin", f.team, "POST", path+"/preview", b, 409, nil)
			require.EqualValues(t, 1, payments.Load())
			continue
		}
		transferCall(t, f, "admin", f.team, "POST", path+"/preview", b, 200, &b)
		b.Reason = "Service restored"
		var a recoveryAttempt
		transferCall(t, f, "admin", f.team, "POST", path+"/confirm", b, 202, &a)
		wait(a.Workflow, "completed")
		var detail failureDetail
		transferCall(t, f, "admin", f.team, "GET", path, nil, 200, &detail)
		require.Equal(t, "completed", detail.Status)
		original, _ := tenant.backend.GetRun(start.ID)
		require.Equal(t, "failed", original.TemporalStatus)
		require.NotEqual(t, original.TemporalRunID, a.Run)
		if correct {
			replacement, err := tenant.backend.GetRun(a.Workflow)
			require.NoError(t, err)
			require.Equal(t, "Fixed", replacement.Input["name"])
			require.Equal(t, "Synthetic", original.Input["name"])
		}
		if def == "invoice" {
			require.Equal(t, []string{"charge"}, a.Reused)
			require.EqualValues(t, 1, charges.Load())
			require.EqualValues(t, 2, mails.Load())
		}
	}
}
