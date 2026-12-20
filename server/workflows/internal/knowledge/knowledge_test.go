package knowledge

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/dbnode"
)

func TestRevokedAndCrossTeamDocumentsAreExcluded(t *testing.T) {
	c := access.StoredConnection{
		TeamID:     "a",
		Connection: dbnode.Connection{Enabled: true},
		Documents: map[string]access.KnowledgeDocument{
			"1": {Name: "policy", State: "ready"},
			"2": {State: "removing"},
			"3": {State: "indexing"},
		},
	}
	hits := []dbnode.Passage{{Source: "1"}, {Source: "2"}, {Source: "3"}, {Source: "unknown"}}
	if got := authorized(hits, c, "a"); len(got) != 1 || got[0].Source != "policy" {
		t.Fatal(got)
	}
	if len(authorized(hits, c, "b")) != 0 {
		t.Fatal("cross-team")
	}
	c.Connection.Enabled = false
	if len(authorized(hits, c, "a")) != 0 {
		t.Fatal("disabled")
	}
	if scope("a", "1") == scope("a", "2") {
		t.Fatal("connection isolation")
	}
}

func TestSplitBoundedUnicode(t *testing.T) {
	s := strings.Repeat("文", 4502)
	parts := Split(s)
	if len(parts) != 4 || strings.Join(parts, "") != s || len(Split("  ")) > 0 ||
		len(Split(strings.Repeat("x", 64001))) > 0 {
		t.Fatal("chunk bounds")
	}
}

type fakeEmbed func(*http.Request) (*http.Response, error)

func (f fakeEmbed) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestEmbeddingsBindInputOrder(t *testing.T) {
	vec := make([]float64, 1536)
	vec[0] = 1
	duplicate := false
	client := &http.Client{Transport: fakeEmbed(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.openai.com" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("destination")
		}
		idx := 0
		if duplicate {
			idx = 1
		}
		b, _ := json.Marshal(
			map[string]any{
				"data": []any{
					map[string]any{"index": 1, "embedding": vec},
					map[string]any{"index": idx, "embedding": make([]float64, 1536)},
				},
			},
		)
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader(string(b))),
		}, nil
	})}
	values, err := requestEmbeddings(context.Background(), client, "test", []string{"a", "b"})
	if err != nil || values[1][0] != 1 || values[0][0] != 0 {
		t.Fatal(err)
	}
	duplicate = true
	if _, err = requestEmbeddings(
		context.Background(),
		client,
		"test",
		[]string{"a", "b"},
	); err == nil {
		t.Fatal("duplicate indexes")
	}
}
