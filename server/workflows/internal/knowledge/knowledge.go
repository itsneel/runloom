package knowledge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/dbnode"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/outboundhttp"
)

const embeddingsEndpoint = "https://api.openai.com/v1/embeddings"

var unavailable = errors.New("knowledge retrieval unavailable")

func Split(text string) []string {
	if len(text) > 64000 || strings.ContainsRune(text, 0) {
		return nil
	}
	remaining := []rune(strings.TrimSpace(text))
	var chunks []string
	for len(remaining) > 0 {
		n := min(len(remaining), 1500)
		if len(remaining) > n {
			for i := n - 1; i >= 1100; i-- {
				if remaining[i] == ' ' || remaining[i] == '\n' {
					n = i + 1
					break
				}
			}
		}
		if chunk := strings.TrimSpace(string(remaining[:n])); chunk != "" {
			chunks = append(chunks, chunk)
		}
		remaining = remaining[n:]
	}
	return chunks
}

func embed(
	ctx context.Context,
	v *access.SecretVault,
	team string,
	text []string,
) ([][]float64, error) {
	key, err := v.Resolve(ctx, team, "knowledge-openai")
	if err != nil || key == "" {
		return nil, errors.New("configure the knowledge-openai team secret")
	}
	client := outboundhttp.Policy{}.Client(
		model.HTTPActivityInput{
			Request:        model.HTTPRequest{URL: embeddingsEndpoint},
			TimeoutSeconds: 20,
		},
	)
	defer client.CloseIdleConnections()
	return requestEmbeddings(ctx, client, key, text)
}

func requestEmbeddings(
	ctx context.Context,
	client *http.Client,
	key string,
	text []string,
) ([][]float64, error) {
	data, _ := json.Marshal(
		map[string]any{
			"input":           text,
			"model":           "text-embedding-3-small",
			"encoding_format": "float",
		},
	)
	req, err := http.NewRequestWithContext(
		ctx,
		"POST",
		embeddingsEndpoint,
		bytes.NewReader(data),
	)
	if err != nil {
		return nil, unavailable
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, unavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, unavailable
	}
	var reply struct {
		Data []struct {
			Index     int
			Embedding []float64
		}
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil || json.Unmarshal(b, &reply) != nil || len(reply.Data) != len(text) {
		return nil, unavailable
	}
	result := make([][]float64, len(text))
	for _, entry := range reply.Data {
		if entry.Index < 0 || entry.Index >= len(text) || result[entry.Index] != nil ||
			len(entry.Embedding) != 1536 {
			return nil, unavailable
		}
		result[entry.Index] = entry.Embedding
	}
	return result, nil
}

func scope(team, id string) string { return team + ":knowledge:" + id }

func Change(
	ctx context.Context,
	v *access.SecretVault,
	team, id string,
	doc access.KnowledgeDocument,
	chunks []string,
) error {
	c, err := v.ResolveConnection(ctx, team, id)
	if err != nil || !c.Vector() {
		return unavailable
	}
	var vectors [][]float64
	if chunks != nil {
		if !c.Enabled {
			return unavailable
		}
		vectors, err = embed(ctx, v, team, chunks)
		if err != nil {
			return err
		}
	} else {
		// An administrator may purge data even after disabling retrieval.
		c.Enabled = true
	}
	return dbnode.Configured().
		ChangeDocument(ctx, c, scope(team, id), doc.ID, doc.Count, chunks, vectors)
}

func authorized(
	hits []dbnode.Passage,
	stored access.StoredConnection,
	team string,
) []dbnode.Passage {
	out := []dbnode.Passage{}
	if stored.TeamID != team || !stored.Connection.Enabled {
		return out
	}
	for _, hit := range hits {
		if doc, ok := stored.Documents[hit.Source]; ok && doc.State == "ready" {
			hit.Source = doc.Name
			out = append(out, hit)
		}
	}
	return out
}

func Retrieve(
	ctx context.Context,
	v *access.SecretVault,
	team, id, question string,
	limit int,
) ([]dbnode.Passage, error) {
	if strings.TrimSpace(question) == "" || len(question) > 6000 || limit < 1 || limit > 10 {
		return nil, unavailable
	}
	c, err := v.ResolveConnection(ctx, team, id)
	if err != nil || !c.Enabled || !c.Vector() {
		return nil, unavailable
	}
	vectors, err := embed(ctx, v, team, []string{question})
	if err != nil {
		return nil, err
	}
	hits, err := dbnode.Configured().Search(ctx, c, scope(team, id), vectors[0], nil, limit)
	if err != nil {
		return nil, unavailable
	}
	// Re-read after both network calls so an in-flight revocation wins.
	state, _, err := v.Directory.Repo.Module("secrets").Read(ctx)
	if err != nil {
		return nil, unavailable
	}
	passages := authorized(hits, state.Connections[team+"/"+id], team)
	if len(passages) == 0 {
		return nil, errors.New("no accessible knowledge passages")
	}
	return passages, nil
}
