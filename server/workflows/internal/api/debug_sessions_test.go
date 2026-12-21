package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type sessionClient struct {
	documentedClient
	in engine.DebugInput
}

func (c *sessionClient) ExecuteWorkflow(
	_ context.Context,
	opts client.StartWorkflowOptions,
	_ any,
	args ...any,
) (client.WorkflowRun, error) {
	var ok bool
	c.in, ok = args[0].(engine.DebugInput)
	if !ok {
		return nil, access.ErrForbidden
	}
	return documentedRun{id: opts.ID}, nil
}

func (c *sessionClient) QueryWorkflow(
	_ context.Context,
	id, _, name string,
	_ ...any,
) (converter.EncodedValue, error) {
	var v any = c.in
	if name == engine.DebugQuery {
		v = engine.DebugState{ID: id, Revision: 1, Status: "paused"}
	}
	payload, err := converter.GetDefaultDataConverter().ToPayload(v)
	return executionValue{payload: payload}, err
}

func TestDebugSessionScopeAndLock(t *testing.T) {
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	c := &sessionClient{}
	s := New(b, c, "test")
	defer s.Close()
	token := uuid.NewString()
	_, err = b.ChangeEditLock(t.Context(), "pay", "a", "a", token, "acquire")
	require.NoError(t, err)
	call := func(method, suffix, owner, body string, code int) {
		r := httptest.NewRequestWithContext(t.Context(),
			method,
			"/api/v1/studio/debug-sessions"+suffix,
			strings.NewReader(body),
		)
		r.Header.Set("X-Runloom-Team", "shop")
		r.Header.Set("X-Runloom-Actor", owner)
		r.Header.Set(editTokenHeader, token)
		w := httptest.NewRecorder()
		s.Handler().
			ServeHTTP(w, r.WithContext(context.WithValue(t.Context(), teamRoleKey{}, "editor")))
		require.Equal(t, code, w.Code, w.Body.String())
		require.NotContains(t, w.Body.String(), token)
	}
	body := `{"definition":{"id":"pay","schema_version":"1.0","name":"Pay",
 "trigger":{"type":"manual"},"steps":[{"type":"activity","id":"one",
 "activity":"runloom.echo"}]},"input":{"token":"never"}}`
	call("POST", "", "a", body, 200)
	raw, err := json.Marshal(c.in)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "never")
	require.NotContains(t, string(raw), token)
	call("GET", "/"+c.in.ID, "b", "", 404)
	call("GET", "/"+c.in.ID, "a", "", 200)
	_, err = b.ChangeEditLock(t.Context(), "pay", "a", "a", token, "release")
	require.NoError(t, err)
	call("GET", "/"+c.in.ID, "a", "", 423)
}

func TestDebugCapabilitiesAreOptInAndAdminOnly(t *testing.T) {
	f := newConsumerFixture(t)
	var response map[string]bool
	check := func(want bool) {
		transferCall(t, f, "admin", f.team, "GET", "debug-capabilities", nil, 200, &response)
		require.Equal(t, want, response["live_http"])
	}
	t.Setenv("RUNLOOM_DEBUG_LIVE_HTTP", "false")
	check(false)
	t.Setenv("RUNLOOM_DEBUG_LIVE_HTTP", "true")
	check(true)
	r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
	r.Header.Set("X-Runloom-Team", f.team)
	r.Header.Set("X-Runloom-Actor", "someone")
	require.False(
		t,
		liveAdmin(r.WithContext(context.WithValue(t.Context(), teamRoleKey{}, "editor"))),
	)
}
