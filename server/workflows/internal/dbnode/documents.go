package dbnode

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/uuid"
)

// ChangeDocument uses the same point IDs for insertion and for cleanup of a
// partially completed write. The source is an opaque document ID, never a path.
func (e Executor) ChangeDocument(
	ctx context.Context,
	c Connection,
	scope, id string,
	count int,
	text []string,
	embeddings [][]float64,
) error {
	remove := text == nil
	doc, err := uuid.Parse(id)
	if err != nil || !c.vectorReady() || scope == "" || count < 1 || count > 64 ||
		!remove && (len(text) != count || len(embeddings) != count) {
		return errVector
	}
	ids := make([]string, count)
	for i := range ids {
		ids[i] = uuid.NewSHA1(doc, []byte(strconv.Itoa(i))).String()
	}
	if c.Provider == "pgvector" {
		c.Provider = "postgres"
		db, err := e.openSQL(c)
		if err != nil {
			return errVector
		}
		defer db.Close()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return errVector
		}
		defer tx.Rollback()
		for i, key := range ids {
			if remove {
				_, err = tx.ExecContext(
					ctx,
					"DELETE FROM public.runloom_vectors WHERE scope=$1 AND id=$2",
					scope,
					key,
				)
			} else {
				meta, _ := json.Marshal(vectorMetadata{Scope: scope, Source: id, Text: text[i]})
				vec, _ := json.Marshal(embeddings[i])
				_, err = tx.ExecContext(
					ctx,
					"INSERT INTO public.runloom_vectors(scope,id,metadata,embedding) "+
						"VALUES ($1,$2,$3::jsonb,$4::vector)",
					scope,
					key,
					string(meta),
					string(vec),
				)
			}
			if err != nil {
				return errVector
			}
		}
		if tx.Commit() != nil {
			return errVector
		}
		return nil
	}
	var points []any
	if !remove {
		for i, key := range ids {
			m := vectorMetadata{Scope: scope, Source: id, Text: text[i]}
			if c.Provider == "qdrant" {
				points = append(
					points,
					map[string]any{"id": key, "vector": embeddings[i], "payload": m},
				)
			} else {
				points = append(
					points,
					map[string]any{"id": key, "values": embeddings[i], "metadata": m},
				)
			}
		}
	}
	if c.Provider == "qdrant" {
		path := fmt.Sprintf("/collections/%s/points", c.Database)
		method := "PUT"
		body := map[string]any{"points": points}
		if remove {
			method = "POST"
			path += "/delete"
			body["points"] = ids
		}
		var result struct{ Status string }
		if e.vectorHTTP(ctx, c, method, path+"?wait=true", body, &result) != nil ||
			result.Status != "ok" {
			return errVector
		}
		return nil
	}
	if remove {
		var out map[string]any
		return e.vectorHTTP(
			ctx,
			c,
			"POST",
			"/vectors/delete",
			map[string]any{"namespace": scope, "ids": ids},
			&out,
		)
	}
	var result struct{ UpsertedCount int }
	if e.vectorHTTP(
		ctx,
		c,
		"POST",
		"/vectors/upsert",
		map[string]any{"namespace": scope, "vectors": points},
		&result,
	) != nil ||
		result.UpsertedCount != count {
		return errVector
	}
	return nil
}
