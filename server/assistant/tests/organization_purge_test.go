package tests

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/assistant/internal/chat"
)

func TestOrganizationPurgeDenied(t *testing.T) {
	token, path := purgeToken(t)
	handler := (&chat.Server{}).Handler()
	body := `{"org_id":"` + uuid.NewString() + `","team_ids":[],"account_ids":[]}`
	for _, tc := range []struct {
		role, token, payload string
		want                 int
	}{
		{"worker", token, body, 403},
		{"auth", uuid.NewString(), body, 401},
		{"auth", token, `{"org_id":""}`, 400},
		{"auth", token, strings.Replace(body, "[]", `["../"]`, 1), 400},
		{"auth", token, body + "{}", 400},
	} {
		if code := requestPurge(t, handler, tc.role, tc.token, tc.payload); code != tc.want {
			t.Errorf("got %d, want %d", code, tc.want)
		}
	}
	old := token
	token = uuid.NewString()

	if err := os.WriteFile(path, []byte(token), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := requestPurge(t, handler, "auth", old, body); code != 401 {
		t.Fatalf("stale token returned %d", code)
	}
	if code := requestPurge(t, handler, "auth", token, `{}`); code != 400 {
		t.Fatalf("rotated token returned %d", code)
	}
	t.Setenv("RUNLOOM_ORGANIZATION_DELETION_ENABLED", "false")
	if code := requestPurge(t, handler, "auth", token, body); code != 403 {
		t.Errorf("disabled endpoint returned %d", code)
	}
}

func TestOrganizationPurgeConversations(t *testing.T) {
	store := liveStore(t)
	token, _ := purgeToken(t)
	handler := (&chat.Server{Store: store}).Handler()
	org := uuid.NewString()
	first := chat.Conversation{ID: uuid.NewString(), Scope: chat.Scope{
		Org: org, Team: uuid.NewString(), User: uuid.NewString(),
	}}
	second := first
	second.ID, second.Scope.Team, second.Scope.Workflow = uuid.NewString(), uuid.NewString(), "demo"
	second.Jobs = []chat.Job{{Status: "queued"}}
	other := first
	other.ID = uuid.NewString()
	other.Scope.Org, other.Scope.Team = uuid.NewString(), uuid.NewString()
	for _, c := range []chat.Conversation{first, second, other} {
		if err := store.Create(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	body := `{"org_id":"` + org + `","team_ids":["` + first.Scope.Team + `"],"account_ids":[]}`
	for range 2 {
		if code := requestPurge(t, handler, "auth", token, body); code != 200 {
			t.Fatalf("purge returned %d", code)
		}
	}
	for _, c := range []chat.Conversation{first, second} {
		if _, err := store.Get(t.Context(), c.ID); !errors.Is(err, chat.ErrNotFound) {
			t.Fatalf("deleted conversation lookup: %v", err)
		}
	}
	if _, err := store.Get(t.Context(), other.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(t.Context(), &second); !errors.Is(err, chat.ErrConflict) {
		t.Fatalf("stale worker update: %v", err)
	}
}

func purgeToken(t *testing.T) (string, string) {
	t.Helper()
	token := uuid.NewString()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUNLOOM_ASSISTANT_PURGE_TOKEN_FILE", path)
	t.Setenv("RUNLOOM_ORGANIZATION_DELETION_ENABLED", "true")
	return token, path
}

func requestPurge(t *testing.T, handler http.Handler, role, token, body string) int {
	t.Helper()
	r := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodPost,
		"/internal/v1/organization-purge",
		strings.NewReader(body),
	)
	r.Header.Set("X-Runloom-Service", role)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w.Code
}
