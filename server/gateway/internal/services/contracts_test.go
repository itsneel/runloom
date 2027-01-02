package services

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type apiPaths map[string]map[string]json.RawMessage

// Exercise the real router against the source contracts in a repository checkout.
// The standalone gateway build has no dependency on generated Studio assets.
func TestContractAccessPolicies(t *testing.T) {
	const root = "../../.."
	if _, err := os.Stat(root + "/api-docs"); os.IsNotExist(err) {
		t.Skip("standalone gateway checkout")
	}
	fragments, err := filepath.Glob(root + "/api-docs/studio/paths/*.json")
	if err != nil || len(fragments) == 0 {
		t.Fatal("missing Studio paths")
	}
	for _, file := range fragments {
		var paths apiPaths
		readContract(t, file, &paths)
		checkPolicies(t, "/api/v1/studio", paths)
	}
	for _, file := range []string{
		"/auth/internal/api/platform.openapi.json",
		"/workflows/internal/api/consumer.openapi.json",
	} {
		var spec struct {
			Servers []struct{ URL string }
			Paths   apiPaths
		}
		readContract(t, root+file, &spec)
		checkPolicies(t, spec.Servers[0].URL, spec.Paths)
	}
}

func readContract(t *testing.T, file string, target any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Clean(file))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}

func checkPolicies(t *testing.T, base string, paths apiPaths) {
	t.Helper()
	parameter := regexp.MustCompile(`\{[^}]+\}`)
	router := consumerBoundary(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}), "consumer.example.test")
	for path, ops := range paths {
		for method := range ops {
			if method == "parameters" || strings.HasPrefix(method, "x-") {
				continue
			}
			target := parameter.ReplaceAllString(base+path, "example")
			req := httptest.NewRequestWithContext(t.Context(), strings.ToUpper(method), target, nil)
			if base == "/api/v1" {
				req.Host = "consumer.example.test"
			}
			handler := router
			if mcpPath(target) {
				handler = privateStudio(router, req.Host)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			want := http.StatusUnauthorized
			if target == exchangePath {
				// Client authentication is performed by Auth at exchange.
				want = http.StatusNoContent
			}
			if w.Code != want {
				t.Errorf(
					"%s %s: expected %d from access policy, got %d",
					method,
					base+path,
					want,
					w.Code,
				)
			}
			if target == exchangePath {
				continue
			}

			// A correctly scoped request must reach the service for token verification.
			authorized := httptest.NewRequestWithContext(t.Context(), req.Method, target, nil)
			authorized.Host = req.Host
			authorized.Header.Set("Authorization", "Bearer example")
			authorized.Header.Set("X-Runloom-Team", "example")
			if strings.HasPrefix(target, "/api/v1/studio/assistant/") {
				authorized.URL.RawQuery = "org_id=example&team_id=example"
			}
			w = httptest.NewRecorder()
			handler.ServeHTTP(w, authorized)
			if w.Code != http.StatusNoContent {
				t.Errorf("%s %s: scoped request blocked with %d", method, base+path, w.Code)
			}
		}
	}
}
