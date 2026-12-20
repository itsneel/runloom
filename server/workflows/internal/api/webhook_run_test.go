package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/protection"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

// Exercise the whole route, including encrypted Temporal payloads, separate
// worker queues, terminal reconciliation, delivery history and an HTTP receiver.
func TestWebhookRunDelivery(t *testing.T) {
	addr := os.Getenv("RUNLOOM_WEBHOOK_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("requires isolated Temporal with Runloom search attributes")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 55*time.Second)
	defer cancel()
	team := "team-" + uuid.NewString()
	queue := "hooks-" + team
	key := t.TempDir() + "/key"
	require.NoError(t, os.WriteFile(key, make([]byte, 32), 0o600))
	t.Setenv("RUNLOOM_SECRETS_KEY_FILE", key)
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "true")
	t.Setenv("RUNLOOM_WEBHOOK_OPTIONS", `{"taskQueue":"`+queue+`","intervalSeconds":2}`)
	opts, err := protection.TemporalOptions(addr, "default")
	require.NoError(t, err)
	c, err := client.Dial(opts)
	require.NoError(t, err)
	defer c.Close()
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	v, err := access.NewSecretVault(nil, key)
	require.NoError(t, err)
	s := New(b, c, team)
	defer s.Close()
	s.orgID = "org"
	s.fileStorage = &runFileStorage{vault: v}
	var mu sync.Mutex
	received := map[string][]string{}
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event struct {
			Kind      string `json:"event_type"`
			Execution struct {
				Run  string `json:"run_id"`
				Test bool   `json:"is_test"`
			} `json:"execution"`
			Workflow struct {
				Version int `json:"version"`
			} `json:"workflow"`
		}
		if json.NewDecoder(r.Body).Decode(&event) != nil ||
			r.Header.Get("Webhook-Signature") == "" ||
			event.Execution.Test != (event.Workflow.Version == 0) {
			t.Error("bad signed event")
		}
		mu.Lock()
		received[event.Execution.Run] = append(received[event.Execution.Run], event.Kind)
		mu.Unlock()
		w.WriteHeader(204)
	}))
	defer receiver.Close()
	target := webhooks.Target{
		Destination: webhooks.Destination{
			ID:     "wh_receiver",
			Name:   "Receiver",
			URL:    receiver.URL,
			Status: "active",
		},
	}
	_, err = target.Rotate(v, team, "", 0)
	require.NoError(t, err)
	require.NoError(t, webhooks.Save(ctx, b, map[string]webhooks.Target{target.ID: target}, 0))
	business := worker.New(c, team, worker.Options{})
	business.RegisterWorkflow(engine.RunloomWorkflow)
	business.RegisterWorkflow(engine.RunloomDraftTestWorkflow)
	require.NoError(t, business.Start())
	defer business.Stop()
	delivery := worker.New(c, queue, worker.Options{})
	webhooks.Register(
		delivery,
		&webhooks.Activities{
			Client: c,
			Open: func(_ context.Context, id string) (store.Backend, error) {
				if id != team {
					t.Error("wrong team")
				}
				return b, nil
			},
			Sender: &webhooks.Sender{Vault: v},
		},
	)
	require.NoError(t, delivery.Start())
	defer delivery.Stop()
	defer c.ScheduleClient().GetHandle(ctx, "webhook-reconciliation-"+team).Delete(ctx)
	replayer, err := worker.NewWorkflowReplayerWithOptions(
		worker.WorkflowReplayerOptions{DataConverter: opts.DataConverter},
	)
	require.NoError(t, err)
	replayer.RegisterWorkflow(engine.RunloomDraftTestWorkflow)
	replayer.RegisterWorkflow(engine.RunloomWorkflow)
	d := model.Definition{
		SchemaVersion: "1.0",
		ID:            "invoice",
		Name:          "Invoice",
		Kind:          "main",
		Trigger:       model.Trigger{Type: "manual"},
		Steps:         []model.Step{{ID: "finish", Type: "end"}},
		Webhooks: []model.Subscription{
			{ID: "notify", Destination: target.ID, Enabled: true, Events: model.WebhookEvents},
		},
	}
	d, err = b.SaveDraft(d)
	require.NoError(t, err)
	start := func(draft bool) string {
		body := map[string]any{"definition_id": d.ID}
		if draft {
			body = map[string]any{"definition": d}
		}
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(ctx, "POST", "/", bytes.NewReader(raw))
		req.Header.Set("X-Runloom-Team", team)
		req.SetPathValue("id", d.ID)
		rec := httptest.NewRecorder()
		if draft {
			s.testWorkflow(rec, req)
		} else {
			require.NoError(t, s.checkSubscriptions(req, d))
			s.startRun(rec, req)
		}
		require.Equal(t, 201, rec.Code, rec.Body.String())
		var run struct {
			ID  string `json:"workflow_id"`
			Run string `json:"run_id"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &run))
		require.NoError(t, c.GetWorkflow(ctx, run.ID, run.Run).Get(ctx, nil))
		require.NoError(
			t,
			replayer.ReplayWorkflowExecution(
				ctx,
				c.WorkflowService(),
				nil,
				"default",
				workflow.Execution{ID: run.ID, RunID: run.Run},
			),
		)
		return run.Run
	}
	check := func(run string) {
		expected := []string{
			"run.started",
			"node.scheduled",
			"node.started",
			"node.completed",
			"run.completed",
		}
		require.Eventually(t, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(received[run]) >= len(expected)
		}, 12*time.Second, 100*time.Millisecond)
		mu.Lock()
		got := append([]string{}, received[run]...)
		mu.Unlock()
		require.ElementsMatch(t, expected, got)
		require.Eventually(t, func() bool {
			rows, err := webhooks.RunRows(ctx, b, run)
			if err != nil || len(rows) != len(expected) {
				return false
			}
			for _, row := range rows {
				if row.Status != "delivered" {
					return false
				}
			}
			return true
		}, 3*time.Second, 100*time.Millisecond)
	}
	off := start(true)
	d.Webhooks[0].IncludeDraftRuns = true
	check(start(true))
	_, err = b.Publish(d.ID)
	require.NoError(t, err)
	check(start(false))
	rows, err := webhooks.RunRows(ctx, b, off)
	require.NoError(t, err)
	require.Empty(t, rows)
	mu.Lock()
	defer mu.Unlock()
	require.Empty(t, received[off])
}
