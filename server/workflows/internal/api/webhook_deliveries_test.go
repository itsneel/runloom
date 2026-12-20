package api

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	enum "go.temporal.io/api/enums/v1"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/store"
	"github.com/itsneel/runloom/workflows/internal/webhooks"
)

func TestWebhookReplay(t *testing.T) {
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	s := New(b, nil, "")
	defer s.Close()
	tc := &executionClient{runs: map[string]enum.WorkflowExecutionStatus{}}
	s.temporal = tc
	key := t.TempDir() + "/key"
	require.NoError(t, os.WriteFile(key, make([]byte, 32), 0o600))
	vault, err := access.NewSecretVault(nil, key)
	require.NoError(t, err)
	s.fileStorage = &runFileStorage{vault: vault}
	ctx := context.Background()
	a := webhooks.Activities{
		Open:   func(context.Context, string) (store.Backend, error) { return b, nil },
		Sender: &webhooks.Sender{Vault: vault},
	}
	targets := map[string]webhooks.Target{
		"abc": {
			Destination: webhooks.Destination{
				Name:   "example",
				ID:     "abc",
				URL:    "https://example.org",
				Status: "active",
			},
		},
	}
	require.NoError(t, webhooks.Save(ctx, b, targets, 0))
	j := webhooks.Job{
		Team:        "demo",
		RunID:       "run",
		EventID:     "evt",
		Destination: "abc",
		Body:        []byte(`{"business":"private"}`),
		At:          time.Now(),
	}
	_, err = a.Prepare(ctx, j)
	require.NoError(t, err)
	require.NoError(t, a.Mark(ctx, webhooks.Ref{Team: "demo", ID: j.Key()}, "failed"))
	call := func(role, method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(
			method,
			"/api/v1/studio/webhook-deliveries"+path,
			bytes.NewBufferString(body),
		)
		r.Header.Set("X-Runloom-Team", "demo")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r.WithContext(context.WithValue(ctx, teamRoleKey{}, role)))
		return w
	}
	other := j
	other.RunID = "another-run"
	_, err = a.Prepare(ctx, other)
	require.NoError(t, err)
	for _, action := range []string{"retry", "cancel"} {
		res := call(
			"editor",
			"POST",
			"?run_id=run",
			`{"action":"`+action+`","ids":["`+other.Key()+`"]}`,
		)
		require.Equal(t, 200, res.Code)
		require.Contains(t, res.Body.String(), `"`+other.Key()+`":"unavailable"`)
	}
	require.NoError(t, a.Mark(ctx, webhooks.Ref{Team: "demo", ID: other.Key()}, "failed"))
	scope := "?run_id=run"
	p := scope + "&id=" + j.Key()
	for _, query := range []string{"", "?run_id=", "?run_id=run&run_id=another-run"} {
		require.Equal(t, 422, call("editor", "GET", query, "").Code)
		require.Equal(t, 422, call("editor", "POST", query, "{}").Code)
	}
	require.Equal(t, 404, call("editor", "GET", scope+"&id="+other.Key(), "").Code)
	list := call("admin", "GET", scope, "")
	require.Equal(t, 200, list.Code)
	require.Contains(t, list.Body.String(), j.Key())
	require.Contains(t, list.Body.String(), `"failed":1`)
	require.Contains(t, list.Body.String(), `"destinations":{"abc":"example"}`)
	require.NotContains(t, list.Body.String(), other.Key())
	require.NotContains(t, call("viewer", "GET", p, "").Body.String(), "private")
	require.NotContains(t, list.Body.String(), "sealed")
	require.Contains(t, call("editor", "GET", p, "").Body.String(), "private")
	body := `{"action":"replay","request_id":"11111111-1111-4111-8111-111111111111","ids":["` +
		j.Key() + `","` + other.Key() + `"]}`
	require.Equal(t, 403, call("viewer", "POST", scope, body).Code)
	for range 2 {
		res := call("editor", "POST", scope, body)
		require.Contains(t, res.Body.String(), "accepted")
		require.Contains(t, res.Body.String(), `"`+other.Key()+`":"unavailable"`)
	}
	require.Equal(t, 1, tc.starts)
	targets["abc"] = webhooks.Target{
		Destination: webhooks.Destination{
			Name:   "example",
			ID:     "abc",
			URL:    "https://other.example.org",
			Status: "active",
		},
	}
	require.NoError(t, webhooks.Save(ctx, b, targets, 1))
	require.Contains(t, call("editor", "POST", scope, body).Body.String(), "changed")
}
