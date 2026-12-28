package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/mcp"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestWebhookDestinations(t *testing.T) {
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	s := New(b, nil, "")
	defer s.Close()
	key := t.TempDir() + "/key"
	require.NoError(t, os.WriteFile(key, make([]byte, 32), 0o600))
	v, err := access.NewSecretVault(nil, key)
	require.NoError(t, err)
	s.fileStorage = &runFileStorage{vault: v}
	viaMCP := false
	call := func(method, id, role, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(
			method,
			"/api/v1/studio/webhook-destinations"+id,
			bytes.NewBufferString(body),
		)
		if viaMCP {
			r = r.WithContext(
				context.WithValue(r.Context(), mcpIdentityKey{}, mcp.Identity{Actor: "operator"}),
			)
		}
		r.Header.Set("X-Runloom-Team", "demo")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), teamRoleKey{}, role)))
		return w
	}
	t.Setenv("RUNLOOM_PRIVATE_HTTP_HOSTS", `["events.internal.example"]`)
	private := `{"name":"Private","url":"https://events.internal.example/receive"}`
	require.Equal(t, 403, call("POST", "", "editor", private).Code)
	require.Equal(t, 422, call("POST", "", "admin", private).Code)
	body := `{"name":"Invoices","url":"https://example.org/events",` +
		`"delivery":{"maximum_attempts":7,"retry_conflict":true}}`
	require.Equal(t, 403, call("POST", "", "viewer", body).Code)
	w := call("POST", "", "editor", body)
	require.Equal(t, 200, w.Code, w.Body.String())
	var x struct {
		Destination struct{ ID string }
		Key         string `json:"signing_key"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &x))
	require.NotEmpty(t, x.Key)
	for _, role := range []string{"editor", "admin", "viewer"} {
		var catalog struct {
			Effective map[string]model.HookPolicy `json:"effective_delivery"`
		}
		res := call("GET", "", role, "")
		require.Equal(t, 200, res.Code)
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &catalog))
		if role == "viewer" {
			require.Empty(t, catalog.Effective)
			continue
		}
		require.Equal(
			t,
			model.HookPolicy{Attempts: 7, Timeout: 15, Age: 24, RetryConflict: true},
			catalog.Effective[x.Destination.ID],
		)
	}
	require.Contains(
		t,
		w.Body.String(),
		`"content":"id_timestamp_body","encoding":"hex","header":"Webhook-Signature",`+
			`"prefix":"sha256="`,
	)
	require.Equal(
		t,
		422,
		call(
			"POST",
			"",
			"admin",
			`{"name":"Bad","url":"https://example.org","signing":{"content":"body",`+
				`"encoding":"hex","header":"host"}}`,
		).Code,
	)
	path := "/" + x.Destination.ID
	update := call(
		"PUT",
		path,
		"admin",
		`{"name":"Invoices","url":"https://example.org/events","revision":1,`+
			`"signing":{"content":"body","encoding":"base64","header":"X-My-Sig",`+
			`"prefix":""}}`,
	)
	require.Equal(t, 200, update.Code, update.Body.String())
	update = call(
		"PUT",
		path,
		"admin",
		`{"name":"Invoices","url":"https://example.org/events","revision":2}`,
	)
	require.Equal(t, 200, update.Code, update.Body.String())
	require.Contains(t, update.Body.String(), `"header":"X-My-Sig"`)
	require.NotContains(t, call("GET", "", "editor", "").Body.String(), x.Key)
	require.Equal(t, 403, call("POST", path+"/rotate", "editor", "").Code)
	require.Equal(t, 200, call("POST", path+"/rotate", "admin", "").Code)
	t.Run("MCP edits cannot silently resume delivery", func(t *testing.T) {
		t.Setenv("RUNLOOM_STEP_UP_ACTIONS", "webhooks")
		require.Equal(t, 200, call("POST", path+"/suspend", "admin", "").Code)
		viaMCP = true
		defer func() { viaMCP = false }()
		// Omitting status normally defaults it to active.
		result := call(
			"PUT",
			path,
			"admin",
			`{"name":"Invoices","url":"https://example.org/events","revision":5}`,
		)
		require.Equal(t, 403, result.Code, result.Body.String())
		require.Contains(t, call("GET", "", "admin", "").Body.String(), `"status":"suspended"`)
	})
	require.Equal(t, 200, call("DELETE", path, "admin", "").Code)
}
