package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type externalClient struct {
	*executionClient
	input   model.RunInput
	kind    any
	updates []client.UpdateWorkflowOptions
}

func (c *externalClient) ExecuteWorkflow(
	ctx context.Context,
	o client.StartWorkflowOptions,
	kind any,
	args ...any,
) (client.WorkflowRun, error) {
	c.input = args[0].(model.RunInput)
	c.kind = kind
	return c.executionClient.ExecuteWorkflow(ctx, o, kind, args...)
}

func (c *externalClient) QueryWorkflow(
	context.Context,
	string,
	string,
	string,
	...any,
) (converter.EncodedValue, error) {
	p, err := converter.GetDefaultDataConverter().ToPayload(model.RunState{
		WaitingSignals: map[string]model.SignalGate{
			"payment.received": {ExternalOnly: true, StepID: "payment", Prompt: "private text"},
			"manual":           {},
		},
		SignalHandlers: map[string]model.SignalHandlerState{
			"order.updated": {
				ID:           "updates",
				ExternalOnly: true,
				Accepting:    true,
				InputSchema:  map[string]any{"type": "object", "required": []any{"order"}},
			},
		},
	})
	return executionValue{payload: p}, err
}

type externalHandle struct{ client.WorkflowUpdateHandle }

func (externalHandle) Get(
	_ context.Context,
	out any,
) error {
	*out.(*string) = "accepted"
	return nil
}

func (c *externalClient) UpdateWorkflow(
	_ context.Context,
	opts client.UpdateWorkflowOptions,
) (client.WorkflowUpdateHandle, error) {
	c.updates = append(c.updates, opts)
	return externalHandle{}, nil
}

func TestExternalSignalAccountAndExecution(t *testing.T) {
	c := &externalClient{
		executionClient: &executionClient{runs: map[string]enumspb.WorkflowExecutionStatus{}},
	}
	f := newConsumerFixtureClient(t, c, "queue")
	tenant, err := f.g.tenant(context.Background(), f.team)
	require.NoError(t, err)
	data, err := os.ReadFile("../../testdata/examples/order-signals.json")
	require.NoError(t, err)
	var raw any
	require.NoError(t, json.Unmarshal(data, &raw))
	schema, err := jsonschema.NewCompiler().Compile("../../testdata/spec/workflow.schema.json")
	require.NoError(t, err)
	require.NoError(t, schema.Validate(raw))
	var draft model.Definition
	require.NoError(t, json.Unmarshal(data, &draft))
	draft.ID = "main" // Match the fixture's grant.
	_, err = tenant.backend.SaveDraft(draft)
	require.NoError(t, err)
	a, other := f.account(), f.account()
	policy := a.Policy
	policy.AllowDraftRuns = true
	policy.Grants[0].Versions = []int{0, 1}
	update := func() {
		w := f.call("PUT", f.adminPath()+"/"+a.ClientID, "admin", "", policy)
		require.Equal(t, 200, w.Code, w.Body.String())
	}
	update()
	body := startBody()
	body["version"] = 0
	start := f.call("POST", "/api/v1/runs", a.ClientID, "order-100", body)
	require.Equal(t, 202, start.Code, start.Body.String())
	require.Equal(t, a.ClientID, c.input.SignalOwner)
	require.Equal(t, "RunloomWorkflowWithExternalSignals", c.kind)
	id := responseID(t, start)
	path := "/api/v1/runs/" + id
	get := f.call("GET", path, a.ClientID, "", nil)
	require.Equal(t, 200, get.Code, get.Body.String())
	require.Contains(t, get.Body.String(), "external_signals")
	require.Contains(t, get.Body.String(), "order.updated")
	require.Contains(t, get.Body.String(), "payment.received")
	require.NotContains(t, get.Body.String(), "private text")
	require.NotContains(t, get.Body.String(), "manual")
	event := map[string]any{"event_id": uuid.NewString(), "payload": map[string]any{}}
	send := func(account, name string, code int) {
		t.Helper()
		w := f.call("POST", path+"/signals/"+name, account, "", event)
		require.Equal(t, code, w.Code, w.Body.String())
	}
	send(other.ClientID, "payment.received", 404)
	original := f.verifier[a.ClientID]
	restricted := original
	restricted.Scopes = []string{"runs:read"}
	f.verifier[a.ClientID] = restricted
	send(a.ClientID, "payment.received", 403)
	require.NotContains(
		t,
		f.call("GET", path, a.ClientID, "", nil).Body.String(),
		"external_signals",
	)
	f.verifier[a.ClientID] = original
	send(a.ClientID, "manual", 409)
	send(a.ClientID, "unknown", 409)
	send(a.ClientID, "order.updated", 422)
	event["actor"] = "intruder"
	send(a.ClientID, "payment.received", 422)
	delete(event, "actor")
	require.Empty(t, c.updates)
	send(a.ClientID, "payment.received", 202)
	event["event_id"] = uuid.NewString()
	event["payload"] = map[string]any{"order": "123"}
	send(a.ClientID, "order.updated", 202)
	require.Len(t, c.updates, 2)
	for _, u := range c.updates {
		require.Equal(t, id, u.WorkflowID)
		require.Equal(t, responseRunID(t, start), u.RunID)
		require.Equal(t, model.ExternalSignalUpdate, u.UpdateName)
		require.Equal(t, "service-account:"+a.ClientID, u.Args[0].(model.WorkflowEvent).Actor)
	}
	policy.Grants[0].Versions = []int{1}
	update()
	send(a.ClientID, "payment.received", 404)
	require.Len(t, c.updates, 2)
}

func TestStudioRejectsExternalSignalsBeforeWaitAndWithoutEventID(t *testing.T) {
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	c := &handlerTestClient{
		documentedClient: &documentedClient{},
		state: model.RunState{
			ExternalSignals: []string{"payment.received", "order.updated"},
		},
	}
	s := New(b, c, "queue")
	defer s.Close()
	for _, name := range []string{"payment.received", "order.updated"} {
		r := httptest.NewRequest(
			"POST",
			"/api/v1/studio/runs/run/signals/"+name,
			strings.NewReader(`{"payload":{}}`),
		)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		require.Equal(t, 403, w.Code, w.Body.String())
	}
	require.Empty(t, c.events)
}
