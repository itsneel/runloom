package api

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	enum "go.temporal.io/api/enums/v1"
	history "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"

	"github.com/itsneel/runloom/workflows/internal/mcp"
	"github.com/itsneel/runloom/workflows/internal/runfailure"
)

type closeHistory struct{ event *history.HistoryEvent }

func (h *closeHistory) HasNext() bool { return h.event != nil }
func (h *closeHistory) Next() (*history.HistoryEvent, error) {
	e := h.event
	h.event = nil
	return e, nil
}

type failureClient struct {
	*executionClient
	t       *testing.T
	id      string
	reads   int
	expired bool
}

func (c *failureClient) GetWorkflowHistory(
	_ context.Context,
	id, rid string,
	wait bool,
	filter enum.HistoryEventFilterType,
) client.HistoryEventIterator {
	require.Equal(c.t, c.id, id)
	require.Equal(c.t, documentedRun{}.GetRunID(), rid)
	require.False(c.t, wait)
	require.Equal(c.t, enum.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT, filter)
	c.reads++
	if c.expired {
		return &closeHistory{}
	}
	cause := temporal.NewApplicationError("private provider secret", "HTTP_RESPONSE_TIMEOUT")
	failure := temporal.GetDefaultFailureConverter().
		ErrorToFailure(runfailure.Close("fetch", "http", cause))
	return &closeHistory{
		&history.HistoryEvent{
			Attributes: &history.HistoryEvent_WorkflowExecutionFailedEventAttributes{
				WorkflowExecutionFailedEventAttributes: &history.
					WorkflowExecutionFailedEventAttributes{
					Failure: failure,
				},
			},
		},
	}
}

func TestFailedRunDetailsForConsumerAndMCP(t *testing.T) {
	c := &failureClient{
		executionClient: &executionClient{runs: map[string]enum.WorkflowExecutionStatus{}},
		t:               t,
	}
	f := newConsumerFixtureClient(t, c, "queue")
	account := f.account()
	c.id = responseID(
		t,
		f.call("POST", "/api/v1/runs", account.ClientID, "failed-run", startBody()),
	)
	read := func(token string) string {
		w := f.call("GET", "/api/v1/runs/"+c.id, token, "", nil)
		require.Equal(t, 200, w.Code, w.Body.String())
		return w.Body.String()
	}
	require.NotContains(t, read(account.ClientID), `"failure"`)
	c.mu.Lock()
	c.runs[c.id] = enum.WORKFLOW_EXECUTION_STATUS_FAILED
	c.mu.Unlock()
	other := f.account()
	require.Equal(t, 404, f.call("GET", "/api/v1/runs/"+c.id, other.ClientID, "", nil).Code)
	require.Zero(t, c.reads)
	check := func(body string) {
		var data struct{ Failure runfailure.Summary }
		require.NoError(t, json.Unmarshal([]byte(body), &data))
		require.Equal(t, "fetch", data.Failure.StepID)
		require.Equal(t, "HTTP_RESPONSE_TIMEOUT", data.Failure.ErrorCode)
		require.NotEmpty(t, data.Failure.Message)
		require.NotContains(t, body, "private provider secret")
	}
	check(read(account.ClientID))
	machine := f.mcpAccount()
	consumerID := c.id
	for _, id := range []mcp.Identity{
		{
			ID:          "personal",
			Role:        "editor",
			Actor:       "editor",
			Org:         f.org,
			Team:        f.team,
			Permissions: []string{"runs:read"},
		},
		{
			ID:          "automation",
			Client:      machine.ClientID,
			Dedicated:   true,
			Actor:       "service-account:" + machine.ClientID,
			Generation:  machine.Generation,
			Role:        "admin",
			Org:         f.org,
			Team:        f.team,
			Permissions: []string{"runs:read"},
			Scopes:      machine.Scopes,
		},
	} {
		if id.Client != "" {
			tool := mcp.Tool{Name: "get_run", Permission: "runs:read"}
			_, err := f.g.callMCP(t.Context(), id, tool, mcp.Arguments{Run: consumerID})
			require.Error(t, err)
			id.Permissions = []string{"runs:read", "runs:start"}
			raw, err := f.g.callMCP(
				t.Context(),
				id,
				mcp.Tool{Name: "start_run", Permission: "runs:start"},
				mcp.Arguments{
					Workflow: "main",
					Version:  1,
					Key:      "mcp-failed-run",
					Input:    json.RawMessage(`{"name":"example"}`),
				},
			)
			require.NoError(t, err)
			var started struct{ ID string }
			data, err := json.Marshal(raw)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(data, &started))
			require.NotEmpty(t, started.ID)
			c.id = started.ID
			c.mu.Lock()
			c.runs[c.id] = enum.WORKFLOW_EXECUTION_STATUS_FAILED
			c.mu.Unlock()
		}
		value, err := f.g.callMCP(
			t.Context(),
			id,
			mcp.Tool{Name: "get_run", Permission: "runs:read"},
			mcp.Arguments{Run: c.id},
		)
		require.NoError(t, err)
		body, err := json.Marshal(value)
		require.NoError(t, err)
		check(string(body))
	}
	require.Equal(t, 3, c.reads)
	c.id = consumerID
	c.expired = true
	require.Contains(t, read(account.ClientID), `"error_code":"RUN_FAILED"`)
}
