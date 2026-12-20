package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/definition"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/protection"
)

// Opt in because crossing the former response-header ceiling takes 31 seconds.
func TestLiveHTTPAttemptAndFailure(t *testing.T) {
	addr := os.Getenv("RUNLOOM_WEBHOOK_TEST_TEMPORAL")
	if addr == "" {
		t.Skip("requires isolated Temporal")
	}
	t.Setenv("RUNLOOM_DEVELOPER_MODE", "true")
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	opts, err := protection.TemporalOptions(addr, "default")
	require.NoError(t, err)
	c, err := client.Dial(opts)
	require.NoError(t, err)
	defer c.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(31 * time.Second):
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	queue := "http-test-" + uuid.NewString()
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(engine.RunloomWorkflow)
	w.RegisterActivityWithOptions(
		(&activities.HTTP{}).Call,
		activity.RegisterOptions{Name: "runloom.internal.http"},
	)
	require.NoError(t, w.Start())
	defer w.Stop()
	for _, seconds := range []int{1, 45} {
		d, err := definition.Normalize(
			model.Definition{
				SchemaVersion: "1.0",
				ID:            "slow-api",
				Name:          "HTTP deadline",
				Steps: []model.Step{
					{
						ID:             "fetch",
						Type:           "http",
						TimeoutSeconds: &seconds,
						HTTP:           &model.HTTPRequest{Method: "GET", URL: server.URL},
					},
				},
			},
		)
		require.NoError(t, err)
		run, err := c.ExecuteWorkflow(
			ctx,
			client.StartWorkflowOptions{TaskQueue: queue, ID: uuid.NewString()},
			engine.RunloomWorkflow,
			model.RunInput{Definition: d},
		)
		require.NoError(t, err)
		err = run.Get(ctx, nil)
		if seconds == 45 {
			require.NoError(t, err)
			continue
		}
		require.Error(t, err)
		summary := (&Server{temporal: c}).failedRun(ctx, run.GetID(), run.GetRunID())
		require.Equal(t, "fetch", summary.StepID)
		require.Equal(t, "HTTP_RESPONSE_TIMEOUT", summary.ErrorCode)
	}
}
