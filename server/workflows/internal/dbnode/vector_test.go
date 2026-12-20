package dbnode

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type vectorRoundTrip func(*http.Request) (*http.Response, error)

func (f vectorRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestVectorQueriesRespectScope(t *testing.T) {
	for _, provider := range []string{"qdrant", "pinecone", "pgvector"} {
		c := Connection{
			ID:       "docs",
			Name:     "Docs",
			Provider: provider,
			Database: "docs",
			Host:     "vectors.example.org",
			Port:     443,
			TLS:      true,
			Enabled:  true,
			Password: "key",
			Access:   "read",
		}
		if provider == "pgvector" {
			c.Username = "app"
		}
		if !c.vectorReady() || c.Public().Password != "" {
			t.Fatal(provider)
		}
		e := Executor{}
		if _, err := e.openSQL(c); err == nil {
			t.Fatal("vector credentials usable for arbitrary SQL")
		}
		c.TLS = false
		if c.Validate() == nil {
			t.Fatal("plaintext")
		}
		c.TLS = true
		if provider == "pgvector" {
			continue
		}
		e.vectorTransport = vectorRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("api-key") != "key" || r.URL.Scheme != "https" {
				t.Fatal("missing authentication")
			}
			response := `{"dimension":3,"status":"ok"}`
			if strings.HasSuffix(r.URL.Path, "/query") {
				b, _ := io.ReadAll(r.Body)
				for _, word := range []string{"runloom_scope", "team-a", "billing"} {
					if !strings.Contains(string(b), word) {
						t.Fatal(string(b))
					}
				}
				response = `{"matches":[{"metadata":{"runloom_scope":"team-a","text":"yes"}},` +
					`{"metadata":{"runloom_scope":"team-b","text":"no"}}]}`
				if provider == "qdrant" {
					response = `{"result":{"points":[{"payload":{"runloom_scope":"team-b",` +
						`"text":"no"}},{"payload":{"runloom_scope":"team-a","text":"yes"}}]}}`
				}
			}
			return &http.Response{
				StatusCode: 200,
				Body:       io.NopCloser(strings.NewReader(response)),
			}, nil
		})
		if e.TestVector(context.Background(), c) != nil {
			t.Fatal(provider)
		}
		hits, err := e.Search(
			context.Background(),
			c,
			"team-a",
			[]float64{1, 2, 3},
			map[string]string{"kind": "billing"},
			4,
		)
		if err != nil || len(hits) != 1 || hits[0].Text != "yes" {
			t.Fatal(hits, err)
		}
	}
}

func TestVectorBounds(t *testing.T) {
	q := VectorSearch{ConnectionID: "search", Embedding: "$" + "{input.vector}", Limit: 5}
	if q.Validate() != nil {
		t.Fatal(q)
	}
	q.Filter = map[string]string{"runloom_scope": "other"}
	if q.Validate() == nil {
		t.Fatal("scope override")
	}
	q.Filter = nil
	q.Limit = 11
	if q.Validate() == nil {
		t.Fatal("unbounded retrieval")
	}
}

func TestManagedDocumentRemovalTargetsExactPoints(t *testing.T) {
	for _, provider := range []string{"pinecone", "qdrant"} {
		c := Connection{
			ID:       "docs",
			Name:     "Docs",
			Provider: provider,
			Database: "docs",
			Host:     "vectors.example.org",
			Port:     443,
			TLS:      true,
			Enabled:  true,
			Password: "key",
			Access:   "read",
		}
		id := "54064538-8b27-4f18-9739-31221f8704be"
		var key string
		e := Executor{
			vectorTransport: vectorRoundTrip(func(r *http.Request) (*http.Response, error) {
				b, _ := io.ReadAll(r.Body)
				if strings.Contains(r.URL.Path, "delete") {
					if key == "" || !strings.Contains(string(b), key) {
						t.Fatal("point identity changed")
					}
				} else {
					var body map[string][]struct{ ID string }
					var raw map[string]json.RawMessage
					if err := json.Unmarshal(b, &raw); err != nil {
						t.Fatal(err)
					}
					delete(raw, "namespace")
					points, _ := json.Marshal(raw)
					if err := json.Unmarshal(points, &body); err != nil {
						t.Fatal(err)
					}
					for _, rows := range body {
						key = rows[0].ID
					}
					if !strings.Contains(string(b), "runloom_scope") ||
						!strings.Contains(string(b), id) {
						t.Fatal("missing access metadata")
					}
				}
				return &http.Response{
					StatusCode: 200,
					Body: io.NopCloser(
						strings.NewReader(`{"upsertedCount":1,"status":"ok"}`),
					),
				}, nil
			}),
		}
		if err := e.ChangeDocument(
			context.Background(),
			c,
			"a",
			id,
			1,
			[]string{"doc"},
			[][]float64{{1}},
		); err != nil {
			t.Fatal(err)
		}
		if err := e.ChangeDocument(context.Background(), c, "a", id, 1, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
}
