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
	const host = "studio.example.test"
	for _, tc := range []struct {
		proxy, peer, chain, host, path string
		want                           int
	}{
		{"", "127.0.0.1", "", host, "mcp", 204},
		{"", "127.0.0.1", "", "localhost:34200", "mcp", 204},
		{"", "10.2.0.2", "10.1.0.2", host, "mcp", 404},
		{"10.2.0.0/24", "10.2.0.2", "", host, "mcp", 404},
		{"10.2.0.0/24", "10.2.0.2", "10.1.0.2", host, "mcp/token", 204},
		{"10.2.0.0/24", "10.2.0.2", "10.1.0.2, 10.2.0.3", host, "studio/mcp/access/status", 204},
		{"10.2.0.0/24", "10.2.0.2", "10.1.0.2, 203.0.113.3", host, "mcp", 404},
		{"", "127.0.0.1", "", "consumer.example.test", "mcp", 404},
		{"10.2.0.0/24", "10.2.0.2", "10.1.0.1", "localhost", "mcp", 404},
		{"10.2.0.0/24", "10.2.0.2", "10.1.0.1", host + ":8443", "mcp", 204},
		{"", "127.0.0.1", "", host, "runs", 404},
	} {
		g, err := privateStudio(next, host, tc.proxy)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequestWithContext(t.Context(), "POST", "/api/v1/"+tc.path, nil)
		r.Host = tc.host
		r.RemoteAddr = "10.0.0.9:1234"
		r.Header.Set("X-Real-IP", tc.peer)
		r.Header.Set("X-Forwarded-For", tc.chain)
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%v: status %d", tc, w.Code)
		}
	}
}

func TestStudioProxyCIDRsMustBePrivate(t *testing.T) {
	for _, cidr := range []string{"10.0.0.0/7", "172.16.0.0/11", "192.168.0.0/15", "::/0"} {
		if _, err := privateStudio(http.NotFoundHandler(), "studio.test", cidr); err == nil {
			t.Errorf("accepted non-private range %s", cidr)
		}
	}
}
