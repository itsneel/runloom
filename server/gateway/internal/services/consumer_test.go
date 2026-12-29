package services

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConsumerBoundary(t *testing.T) {
	type observed struct {
		uri, host, body string
		header          http.Header
	}
	requests := make(chan observed, 1)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		requests <- observed{r.RequestURI, r.Host, string(body), r.Header}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()
	for _, key := range []string{
		"RUNLOOM_AUTH_URL", "RUNLOOM_WORKFLOWS_URL", "RUNLOOM_MANAGEMENT_URL",
	} {
		t.Setenv(key, backend.URL)
	}
	t.Setenv("RUNLOOM_CONSUMER_HOST", "consumer.example.test")
	gateway, err := NewGateway()
	if err != nil {
		t.Fatal(err)
	}

	const api = "/api/v1/"
	const upload = "runs/run-1/callbacks/proof/uploads/file-1"
	for _, tc := range []struct{ method, path, query, wantQuery, body string }{
		{"GET", "workflows", "limit=5&after=2", "?after=2&limit=5", ""},
		{"GET", "workflows/sample", "limit=7", "?limit=7", ""},
		{"GET", "runs", "definition_id=email&limit=4", "?definition_id=email&limit=4", ""},
		{"GET", "runs/run-1", "limit=10", "", ""},
		{"POST", "runs", "definition_id=extra", "", "{}"},
		{"POST", "runs/run-1/cancel", "", "", ""},
		{"POST", "runs/run-1/signals/paid", "", "", "{}"},
		{"POST", "runs/run-1/callbacks/proof", "", "", "{}"},
		{"POST", "runs/run-1/callbacks/proof/uploads", "", "", "{}"},
		{"PUT", upload, "", "", "file bytes"},
		{"POST", "oauth/token", "", "", "grant_type=client_credentials"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			target := api + tc.path + "?unrelated=drop&" + tc.query
			body := tc.body
			if body == "" {
				body = "{}"
			}
			r := httptest.NewRequestWithContext(
				t.Context(),
				tc.method,
				target,
				strings.NewReader(body),
			)
			r.Host = "consumer.example.test:443"
			auth := "Bearer example"
			content := "application/json"
			if tc.path == "oauth/token" {
				auth = "Basic example"
				content = "application/x-www-form-urlencoded"
			}
			if tc.path == upload {
				content = "application/pdf"
			}
			r.Header.Set("Authorization", auth)
			r.Header.Set("Content-Type", content)
			r.Header.Set("Idempotency-Key", "sample-id")
			r.Header.Set("X-Runloom-Team", "team")
			extra := []string{
				"X-Extra", "Cookie", "X-Forwarded-For", "Forwarded", "X-Runloom-Actor",
				"X-Runloom-Service", "X-HTTP-Method-Override", "Origin", "Referer", "Traceparent",
			}
			for _, h := range extra {
				r.Header.Set(h, "untrusted")
			}
			w := httptest.NewRecorder()
			gateway.ServeHTTP(w, r)
			if w.Code != 204 {
				t.Fatalf("unexpected status %d", w.Code)
			}
			got := <-requests
			if got.uri != api+tc.path+tc.wantQuery || got.body != tc.body ||
				got.host != strings.TrimPrefix(backend.URL, "http://") {
				t.Errorf("unexpected downstream request %q %q", got.uri, got.host)
			}
			for _, h := range extra {
				if got.header.Get(h) != "" {
					t.Errorf("unexpected header %s", h)
				}
			}
			start := tc.path == "runs" && tc.method == "POST"
			if got.header.Get("Authorization") != auth ||
				(got.header.Get("X-Runloom-Team") == "team") != (tc.path != "oauth/token") ||
				(got.header.Get("Content-Type") == content) != (tc.body != "") ||
				(got.header.Get("Idempotency-Key") == "sample-id") != start {
				t.Error("route-specific headers did not match")
			}
		})
	}
}

func TestConsumerBoundaryStopsBeforeProxy(t *testing.T) {
	gateway := consumerBoundary(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected downstream request")
	}), "consumer.example.test")
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "runs", 401},
		{"GET", "runs?limit=1&limit=2", 400},
		{"GET", "runs?after=%zz", 400},
		{"GET", "runs/invalid%2Fpath", 404},
		{"HEAD", "runs", 404},
		{"POST", "oauth/token?client_secret=example", 400},
		{"POST", "runs", 400},
		{"PUT", "runs/one/callbacks/step/uploads/id", 400},
		{"POST", "runs/one/pause", 404},
		{"GET", "workflows/a/b", 404},
		{"DELETE", "runs/one", 404},
		{"GET", "studio/me", 404},
		{"GET", "openapi.json", 404},
		{"GET", "oauth/token", 405},
		{"GET", "runs/one", 400},
	} {
		r := httptest.NewRequestWithContext(t.Context(), tc.method, "/api/v1/"+tc.path, nil)
		r.Host = "CONSUMER.EXAMPLE.TEST:443"
		if tc.path != "runs" {
			r.Header.Set("Authorization", "Bearer example")
		}
		if tc.method == "POST" && tc.path == "runs" {
			r.Header.Add("Idempotency-Key", "one")
			r.Header.Add("Idempotency-Key", "two")
		}
		if tc.method == "PUT" {
			r.Header.Set("Content-Encoding", "gzip")
		}
		if tc.path == "runs/one" {
			r.Header.Add("Authorization", "Bearer duplicate")
		}
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, r)
		if tc.status == 404 && !strings.Contains(w.Body.String(), `"code":"not_found"`) {
			t.Error("missing JSON not_found error")
		}
		if w.Code != tc.status {
			t.Errorf("%s %s got %d want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
}

func TestSharedConsumerBoundary(t *testing.T) {
	for _, tc := range []struct{ resource, query, cookie string }{
		{"runs", "limit=2", ""},
		{"studio/me", "limit=2&extra=test", "studio=example"},
		{"platform/organizations", "limit=2&extra=test", "studio=example"},
	} {
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != tc.query || r.Header.Get("Cookie") != tc.cookie ||
				r.RequestURI != r.URL.RequestURI() {
				t.Errorf("unexpected routing for %s", tc.resource)
			}
			w.WriteHeader(http.StatusNoContent)
		})
		target := "/api/v1/" + tc.resource + "?limit=2&extra=test"
		r := httptest.NewRequestWithContext(t.Context(), "GET", target, nil)
		r.Header.Set("Cookie", "studio=example")
		r.Header.Set("Authorization", "Bearer example")
		w := httptest.NewRecorder()
		consumerBoundary(next, "").ServeHTTP(w, r)
		if w.Code != http.StatusNoContent {
			t.Errorf("unexpected status %d", w.Code)
		}
	}
}

func TestConsumerOnlyListener(t *testing.T) {
	const host = "consumer.example.test"
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	for _, tc := range []struct {
		host, method, path string
		exchange           bool
		want               int
	}{
		{host, "GET", "workflows", false, 204},
		{host, "GET", "studio/me", false, 404},
		{host, "GET", "health", false, 404},
		{host, "POST", "mcp", true, 404},
		{host, "GET", "openapi.json", true, 404},
		{host, "POST", "oauth/token", false, 404},
		{host, "POST", "oauth/token", true, 204},
		{"studio.example.test", "GET", "workflows", true, 404},
		{"studio.example.test", "GET", "studio/me", true, 404},
	} {
		r := httptest.NewRequestWithContext(t.Context(), tc.method, "/api/v1/"+tc.path, nil)
		r.Host = tc.host
		r.Header.Set("Authorization", "Bearer test")
		w := httptest.NewRecorder()
		consumerOnly(consumerBoundary(next, host), host, tc.exchange).ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v got %d", tc, w.Code)
		}
	}
}
