package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestWorkflowEditLockEnforcesAllMutationRoutes(t *testing.T) {
	b, err := store.New(t.TempDir())
	require.NoError(t, err)
	s := New(b, nil, "test")
	defer s.Close()
	call := func(method, path, body, actor, token string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Runloom-Actor", actor)
		r.Header.Set(editTokenHeader, token)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		require.Equal(t, code, w.Code, w.Body.String())
		return w
	}
	draft := `{"schema_version":"1.0","id":"edit-test","name":"Edit test",` +
		`"trigger":{"type":"manual"},"steps":[{"id":"echo","type":"activity",` +
		`"activity":"runloom.echo"}]}`
	call("POST", "/api/v1/studio/definitions", draft, "alice", "", 200)
	commits, err := b.ListCommits("edit-test", 10)
	require.NoError(t, err)
	token := uuid.NewString()
	lockURL := "/api/v1/studio/definitions/edit-test/edit-lock"
	call("POST", lockURL, "", "alice", token, 200)
	status := call("GET", lockURL, "", "bob", "", 200)
	require.NotContains(t, status.Body.String(), token)
	call("POST", lockURL, "", "bob", uuid.NewString(), 423)
	call("DELETE", lockURL, "", "bob", token, 423)
	for _, owner := range []string{"alice", "bob"} {
		call("POST", "/api/v1/studio/definitions", draft, owner, "", 423)
		call("POST", "/api/v1/studio/definitions/edit-test/publish", "{}", owner, "", 423)
		call(
			"POST",
			"/api/v1/studio/definitions/edit-test/commits/"+commits[0].CommitID+"/restore",
			"{}",
			owner,
			"",
			423,
		)
		call(
			"POST",
			"/api/v1/studio/definitions/edit-test/project",
			`{"project_id":"default"}`,
			owner,
			"",
			423,
		)
	}
	call("POST", "/api/v1/studio/definitions", draft, "bob", token, 423)
	call("GET", "/api/v1/studio/definitions/edit-test?version=0", "", "bob", "", 200)
	call("POST", "/api/v1/studio/definitions", draft, "alice", token, 200)
	call("POST", "/api/v1/studio/definitions/edit-test/publish", "{}", "alice", token, 200)
	call(
		"POST",
		"/api/v1/studio/definitions/edit-test/commits/"+commits[0].CommitID+"/restore",
		"{}",
		"alice",
		token,
		200,
	)
	call(
		"POST",
		"/api/v1/studio/definitions/edit-test/project",
		`{"project_id":"default"}`,
		"alice",
		token,
		200,
	)
	call("DELETE", lockURL, "", "alice", token, 200)
	call("POST", "/api/v1/studio/definitions", draft, "alice", token, 423)
	call("POST", "/api/v1/studio/definitions", draft, "bob", "", 200)
	status = call("GET", lockURL, "", "bob", "", 200)
	var lock store.EditLockStatus
	require.NoError(t, json.Unmarshal(status.Body.Bytes(), &lock))
	require.False(t, lock.Locked)
	call("POST", lockURL, "", "alice", "not-a-token", 423)
}

type pausedPublishCatalog struct {
	store.Catalog
	entered chan struct{}
	resume  chan struct{}
}

func (p *pausedPublishCatalog) PublishWithCommit(
	id string,
	meta store.CommitMeta,
) (model.Definition, bool, error) {
	if meta.Actor == "alice" {
		close(p.entered)
		<-p.resume
	}
	return p.Catalog.PublishWithCommit(id, meta)
}

func TestConcurrentWorkflowPublish(t *testing.T) {
	backend, err := store.New(t.TempDir())
	require.NoError(t, err)
	_, err = backend.SaveDraft(model.Definition{
		SchemaVersion: "1.0",
		ID:            "invoice",
		Name:          "Invoice",
		Steps:         []model.Step{{ID: "done", Type: "end"}},
	})
	require.NoError(t, err)
	modules := store.Bind(backend)
	catalog := &pausedPublishCatalog{modules.Catalog, make(chan struct{}), make(chan struct{})}
	modules.Catalog = catalog
	s := NewModules(modules, nil, "test")
	defer s.Close()
	resume := sync.OnceFunc(func() { close(catalog.resume) })
	defer resume()
	publish := func(actor, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(
			"POST",
			"/api/v1/studio/definitions/invoice/publish",
			strings.NewReader(body),
		)
		r.Header.Set("X-Runloom-Actor", actor)
		r.Header.Set("X-Runloom-Commit-Message", "Header fallback")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- publish("alice", `{"message":"承認フロー"}`) }()
	select {
	case <-catalog.entered:
	case response := <-first:
		t.Fatalf("first publish returned early: %d %s", response.Code, response.Body.String())
	case <-time.After(5 * time.Second):
		t.Fatal("first publish did not reach storage")
	}
	require.Equal(t, 423, publish("bob", "{}").Code)
	resume()
	require.Equal(t, 200, (<-first).Code)
	require.Equal(t, 200, publish("bob", "").Code)
	publishes, err := backend.ListPublishes("invoice")
	require.NoError(t, err)
	require.Len(t, publishes, 1)
	require.Equal(t, "alice", publishes[0].Actor)
	require.Equal(t, "承認フロー", publishes[0].Message)
}
