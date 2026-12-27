package passwords

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecovery(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "admin")
	if err := os.WriteFile(token, []byte("synthetic-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	var resets, mails, logouts int
	var down, changed bool
	var previous string
	users := []user{
		{ID: "active", Email: "active@example.test", Enabled: true, EmailVerified: true},
		{ID: "unknown", Email: "unverified@example.test", Enabled: true},
		{ID: "federated", FederationLink: "ldap", Enabled: true},
		{ID: "machine", ServiceAccountClientID: "client"},
		{ID: "broker"},
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic-token" {
			t.Error("missing auth")
		}
		path := strings.TrimPrefix(r.URL.Path, "/admin/realms/runloom/")
		switch {
		case path == "users":
			switch r.URL.Query().Get("first") {
			case "0":
				send(t, w, users[:2])
			case "2":
				send(t, w, users[2:])
			default:
				send(t, w, []user{})
			}
		case path == "logout-all" && r.Method == "POST":
			logouts++
			send(t, w, map[string]any{"failedRequests": []string{}})
		case path == "users/broker/credentials":
			send(t, w, []string{})
		case strings.HasSuffix(path, "/credentials"):
			send(t, w, []map[string]string{{"type": "password"}})
		case path == "users/active" || path == "users/unknown":
			u := users[0]
			if path == "users/unknown" {
				u = users[1]
			}
			if changed {
				u.Email = "changed@example.test"
			}
			send(t, w, u)
		case (path == "users/active/reset-password" ||
			path == "users/unknown/reset-password") && r.Method == "PUT":
			var c password
			if json.NewDecoder(r.Body).Decode(&c) != nil || !c.Temporary || len(c.Value) < 30 ||
				c.Type != "password" ||
				previous == c.Value {
				t.Error("expected unique temporary password")
			}
			previous = c.Value
			resets++
			w.WriteHeader(204)
		case path == "users/active/execute-actions-email" && r.Method == "PUT":
			var actions []string
			if r.URL.Query().Get("lifespan") != "900" ||
				json.NewDecoder(r.Body).Decode(&actions) != nil ||
				len(actions) != 1 ||
				actions[0] != "UPDATE_PASSWORD" {
				t.Error("wrong recovery action")
			}
			mails++
			if down {
				http.Error(w, "secret provider detail", http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected call %s", path)
			w.WriteHeader(400)
		}
	}))
	defer s.Close()
	state := filepath.Join(dir, "recovery")
	invoke := func(mode, confirm string) error {
		return Run(
			t.Context(),
			[]string{
				"--mode",
				mode,
				"--url",
				s.URL,
				"--token-file",
				token,
				"--state",
				state,
				"--confirm",
				confirm,
			},
		)
	}
	if err := invoke("plan", ""); err != nil {
		t.Fatal(err)
	}
	if invoke("reset", "bad") == nil || resets+mails+logouts != 0 {
		t.Fatal("missing confirmation")
	}
	plan, err := os.ReadFile(filepath.Join(state, "plan.json")) // #nosec G304 -- test fixture
	if err != nil || strings.Contains(string(plan), "@") {
		t.Fatal("invalid plan")
	}
	confirm := fingerprint(plan)
	if invoke("email", confirm) == nil {
		t.Fatal("sent early")
	}
	for range 2 {
		if err = invoke("reset", confirm); err != nil {
			t.Fatal(err)
		}
	}
	if resets != 2 || logouts < 1 || mails != 0 {
		t.Fatal("wrong reset scope")
	}
	changed = true
	if invoke("email", confirm) == nil || mails != 0 {
		t.Fatal("sent to changed address")
	}
	changed = false
	down = true
	if err = invoke(
		"email",
		confirm,
	); err == nil ||
		strings.Contains(err.Error(), "secret provider detail") {
		t.Fatal("SMTP failure not safe")
	}
	down = false
	for range 2 {
		if err = invoke("email", confirm); err != nil {
			t.Fatal(err)
		}
	}
	if mails != 2 || resets != 2 {
		t.Fatal("did not resume safely")
	}
	audit, err := os.ReadFile(filepath.Join(state, "audit.jsonl")) // #nosec G304 -- test fixture
	if err != nil || strings.Contains(string(audit), previous) ||
		strings.Contains(string(audit), "@") ||
		strings.Contains(string(audit), "synthetic-token") {
		t.Fatal("unsafe audit")
	}
	if err = os.Remove(filepath.Join(state, "audit.jsonl")); err != nil {
		t.Fatal(err)
	}
	if invoke("reset", confirm) == nil || resets != 2 {
		t.Fatal("missing journal allowed duplicate resets")
	}
}

func TestUnsafeOrigin(t *testing.T) {
	for _, url := range []string{
		"http://id.example.com", "https://user:pw@id.example.com",
		"https://example.com/?x=y", "https://example.com/#admin",
	} {
		if validURL(url) {
			t.Fatalf("accepted %s", url)
		}
	}
}

func send(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Error(err)
	}
}
