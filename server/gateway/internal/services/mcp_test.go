package services

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGatewayKeepsMCPPrivate(t *testing.T) {
	for _, key := range []string{
		"RUNLOOM_AUTH_URL", "RUNLOOM_WORKFLOWS_URL", "RUNLOOM_MANAGEMENT_URL",
	} {
		t.Setenv(key, "http://127.0.0.1:1")
	}
	g, err := NewGateway()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/v1/mcp", "/api/v1/mcp/token",
		"/api/v1/studio/mcp/access/status", "/api/v1/studio/mcp/activity",
	} {
		r := httptest.NewRequestWithContext(t.Context(), "POST", path, nil)
		r.Header.Set("X-Real-IP", "127.0.0.1")
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Errorf("public %s returned %d", path, w.Code)
		}
	}
}

func TestPrivateStudioListener(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(studioListenerKey{}) != true {
			t.Error("missing private context")
		}
		w.WriteHeader(204)
	})
	const studio = "studio.example.test"
	for _, tc := range []struct {
		configured, host, path, forwarded string
		want                              int
	}{
		{studio, studio, "mcp", "", 204},
		{studio, "STUDIO.example.test:8443", "mcp/token", "203.0.113.10", 204},
		{studio, studio, "studio/mcp/access/status", "10.1.0.1", 204},
		{studio, studio, "studio/mcp/activity", "unknown", 204},
		{studio, "consumer.example.test", "mcp", "", 404},
		{studio, "consumer.example.test", "mcp/token", "10.1.0.1", 404},
		{studio, "localhost:34200", "mcp", "", 404},
		{studio, studio, "runs", "", 404},
		{studio, studio, "oauth/token", "", 404},
		{studio, studio, "workflows", "", 404},
		{"localhost:4200", "localhost:34200", "mcp", "", 204},
		{"localhost", "127.0.0.1:34200", "mcp", "", 204},
		{"localhost", "consumer.example.test", "mcp", "", 404},
	} {
		g := privateStudio(next, tc.configured)
		r := httptest.NewRequestWithContext(t.Context(), "POST", "/api/v1/"+tc.path, nil)
		r.Host = tc.host
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
			r.Header.Set("X-Real-IP", "127.0.0.1")
		}
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%v: status %d", tc, w.Code)
		}
	}
}
