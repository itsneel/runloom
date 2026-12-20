package api

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/consumer"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/mcp"
	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestConsumerExecutionLive(t *testing.T) {
	address := os.Getenv("RUNLOOM_TEST_TEMPORAL_ADDRESS")
	if address == "" {
		t.Skip("set RUNLOOM_TEST_TEMPORAL_ADDRESS for disposable Temporal checks")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := client.Dial(client.Options{HostPort: address})
	require.NoError(t, err)
	defer c.Close()
	queue := "consumer-" + uuid.NewString()
	f := newConsumerFixtureClient(t, c, queue)
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(engine.RunloomWorkflow)
	w.RegisterActivityWithOptions(activities.Echo, activity.RegisterOptions{Name: "runloom.echo"})
	require.NoError(t, w.Start())
	defer w.Stop()
	a := f.account()
	response := f.call("POST", "/api/v1/runs", a.ClientID, "real-temporal", startBody())
	require.Equal(t, 202, response.Code, response.Body.String())
	id := responseID(t, response)
	execution := responseRunID(t, response)
	require.NotEqual(t, id, execution)
	var result model.RunResult
	require.NoError(t, c.GetWorkflow(ctx, id, "").Get(ctx, &result))
	response = f.call("GET", "/api/v1/runs/"+id, a.ClientID, "", nil)
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), `"status":"completed"`)
	require.Equal(t, execution, responseRunID(t, response))
	first, err := c.DescribeWorkflowExecution(ctx, id, "")
	require.NoError(t, err)
	response = f.call("POST", "/api/v1/runs", a.ClientID, "real-temporal", startBody())
	require.Equal(t, 202, response.Code, response.Body.String())
	require.Equal(t, id, responseID(t, response))
	require.Equal(t, first.WorkflowExecutionInfo.Execution.RunId, execution)
	require.Equal(t, execution, responseRunID(t, response))
	next, err := c.DescribeWorkflowExecution(ctx, id, "")
	require.NoError(t, err)
	require.Equal(
		t,
		first.WorkflowExecutionInfo.Execution.RunId,
		next.WorkflowExecutionInfo.Execution.RunId,
	)
	draft, err := tenant.backend.Get("main", nil)
	require.NoError(t, err)
	// Start the saved draft through the consumer endpoint and verify the worker executed its
	// snapshot.
	draft.Version = 0
	draft.Output = map[string]any{"name": "${input.name}", "execution": "${run.run_id}"}
	_, err = tenant.backend.SaveDraft(draft)
	require.NoError(t, err)
	policy := a.Policy
	policy.AllowDraftRuns = true
	policy.Grants[0].Versions = []int{0, 1}
	response = f.call("PUT", f.adminPath()+"/"+a.ClientID, "admin", "", policy)
	require.Equal(t, 200, response.Code, response.Body.String())
	draftBody := startBody()
	draftBody["version"] = 0
	response = f.call("POST", "/api/v1/runs", a.ClientID, "real-consumer-draft", draftBody)
	require.Equal(t, 202, response.Code, response.Body.String())
	var draftResult model.RunResult
	require.NoError(t, c.GetWorkflow(ctx, responseID(t, response), "").Get(ctx, &draftResult))
	draftID := responseRunID(t, response)
	require.NotEqual(t, execution, draftID)
	require.Equal(t, map[string]any{"name": "Avery", "execution": draftID}, draftResult.Output)
	editor := mcp.Identity{
		ID:          "personal",
		Role:        "editor",
		Actor:       "editor",
		Org:         f.org,
		Team:        f.team,
		Permissions: []string{"runs:read"},
	}
	detail, err := f.g.callMCP(
		ctx,
		editor,
		mcp.Tool{Name: "get_run", Permission: "runs:read"},
		mcp.Arguments{Run: responseID(t, response)},
	)
	require.NoError(t, err)
	var snapshot runSnapshot
	require.NoError(t, json.Unmarshal(detail.(json.RawMessage), &snapshot))
	require.Equal(t, draftID, snapshot.RunID)
	require.Equal(t, responseID(t, response), snapshot.WorkflowID)
	draft.Output = nil
	draft.Version = 0
	draft.Steps = []model.Step{{ID: "pause", Type: "pause", Message: "Await cancel"}}
	_, err = tenant.backend.SaveDraft(draft)
	require.NoError(t, err)
	_, err = tenant.backend.Publish("main")
	require.NoError(t, err)
	require.NoError(t, f.directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		account := s.ServiceAccounts[a.ClientID]
		account.Grants[0].Versions = []int{1, 2}
		s.ServiceAccounts[a.ClientID] = account
		return nil
	}))
	body := startBody()
	body["version"] = 2
	response = f.call("POST", "/api/v1/runs", a.ClientID, "cancel-live", body)
	require.Equal(t, 202, response.Code, response.Body.String())
	id = responseID(t, response)
	response = f.call("POST", "/api/v1/runs/"+id+"/cancel", a.ClientID, "", nil)
	require.Equal(t, 202, response.Code, response.Body.String())
	require.Eventually(t, func() bool {
		response := f.call("GET", "/api/v1/runs/"+id, a.ClientID, "", nil)
		return response.Code == 200 && stringsContainsCanceled(response.Body.String())
	}, 10*time.Second, 100*time.Millisecond)
	draft.Version = 0
	draft.Steps = []model.Step{
		{
			ID:          "decision",
			Type:        "callback",
			CallbackKey: "reviewed",
			Prompt:      "Await review",
			OnTimeout:   "fail",
		},
	}
	draft.Output = "${steps.decision.output}"
	_, err = tenant.backend.SaveDraft(draft)
	require.NoError(t, err)
	_, err = tenant.backend.Publish("main")
	require.NoError(t, err)
	require.NoError(t, f.directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		account := s.ServiceAccounts[a.ClientID]
		account.Grants[0].Versions = append(account.Grants[0].Versions, 3)
		s.ServiceAccounts[a.ClientID] = account
		return nil
	}))
	body["version"] = 3
	response = f.call("POST", "/api/v1/runs", a.ClientID, "callback-live", body)
	require.Equal(t, 202, response.Code, response.Body.String())
	id = responseID(t, response)
	path := "/api/v1/runs/" + id + "/callbacks/decision"
	payload := map[string]any{"payload": map[string]any{"approved": true}}
	other := f.account()
	require.Equal(t, 404, f.call("POST", path, other.ClientID, "", payload).Code)
	identity := f.verifier[a.ClientID]
	f.verifier["no-callback"] = consumer.Identity{
		ClientID:   identity.ClientID,
		Subject:    identity.Subject,
		Generation: identity.Generation,
		Scopes:     []string{"runs:start"},
	}
	require.Equal(t, 403, f.call("POST", path, "no-callback", "", payload).Code)
	require.Equal(
		t,
		422,
		f.call(
			"POST",
			path,
			a.ClientID,
			"",
			map[string]any{"actor": "other", "payload": true},
		).Code,
	)
	require.Equal(t, 409, f.call("POST", path+"-missing", a.ClientID, "", payload).Code)
	require.Eventually(
		t,
		func() bool { return f.call("POST", path, a.ClientID, "", payload).Code == 202 },
		5*time.Second,
		50*time.Millisecond,
	)
	var callbackResult model.RunResult
	require.NoError(t, c.GetWorkflow(ctx, id, "").Get(ctx, &callbackResult))
	require.Equal(
		t,
		map[string]any{"actor": "service-account:" + a.ClientID, "payload": payload["payload"]},
		callbackResult.Output,
	)
	require.Equal(t, 409, f.call("POST", path, a.ClientID, "", payload).Code)
}

func stringsContainsCanceled(body string) bool {
	var value struct {
		Status string `json:"status"`
	}
	return json.Unmarshal([]byte(body), &value) == nil && value.Status == "canceled"
}
