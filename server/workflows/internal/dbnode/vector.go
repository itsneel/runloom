package dbnode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type VectorSearch struct {
	ConnectionID string            `json:"connection_id"`
	Embedding    string            `json:"embedding,omitempty"`
	Question     string            `json:"question,omitempty"`
	Limit        int               `json:"limit"`
	Filter       map[string]string `json:"filter,omitempty"`
}
type Passage struct {
	Source string  `json:"source"`
	Text   string  `json:"text"`
	Score  float64 `json:"score"`
}

var (
	errVector = errors.New(
		"vector request failed, check the destination, credential, index and vector dimensions",
	)
	fieldName    = regexp.MustCompile("^[a-z][a-z0-9_-]{0,63}$")
	embeddingRef = regexp.MustCompile(`^\$\{[^{}]+\}$`)
)

func (q VectorSearch) Validate() error {
	if q.Question != "" {
		if strings.TrimSpace(q.Question) == "" || len(q.Question) > 6000 || q.Embedding != "" ||
			q.Filter != nil {
			return errVector
		}
	} else if !embeddingRef.MatchString(q.Embedding) {
		return errVector
	}
	if !ID.MatchString(q.ConnectionID) || q.Limit < 1 || q.Limit > 10 || len(q.Filter) > 10 {
		return errVector
	}
	for k, v := range q.Filter {
		if !fieldName.MatchString(k) || k == "runloom_scope" || k == "text" || k == "source" ||
			len(v) > 200 {
			return errVector
		}
	}
	return nil
}

func (c Connection) Vector() bool {
	return c.Provider == "qdrant" || c.Provider == "pinecone" || c.Provider == "pgvector"
}

func (c Connection) vectorReady() bool {
	return c.Vector() && c.Enabled && c.Password != "" && c.Validate() == nil
}

func (e Executor) vectorHTTP(
	ctx context.Context,
	c Connection,
	method, path string,
	body, out any,
) error {
	if !c.vectorReady() || c.Provider == "pgvector" {
		return errVector
	}
	var content io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return errVector
		}
		content = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		method,
		"https://"+net.JoinHostPort(c.Host, strconv.Itoa(c.Port))+path,
		content,
	)
	if err != nil {
		return errVector
	}
	req.Header.Set("Api-Key", c.Password)
	req.Header.Set("Content-Type", "application/json")
	if c.Provider == "pinecone" {
		req.Header.Set("X-Pinecone-API-Version", "2025-10")
	}
	client := http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			DialContext:        e.Network.DialContext,
			DisableKeepAlives:  true,
			DisableCompression: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if e.vectorTransport != nil {
		client.Transport = e.vectorTransport
	}
	res, err := client.Do(req)
	if err != nil {
		return errVector
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20+1))
	if err != nil || len(b) > 1<<20 || res.StatusCode < 200 || res.StatusCode >= 300 ||
		json.Unmarshal(b, out) != nil {
		return errVector
	}
	return nil
}

func (e Executor) TestVector(ctx context.Context, c Connection) error {
	if !c.vectorReady() {
		return errVector
	}
	switch c.Provider {
	case "pgvector":
		c.Provider = "postgres"
		db, err := e.openSQL(c)
		if err != nil {
			return errVector
		}
		defer db.Close()
		rows, err := db.QueryContext(
			ctx,
			"SELECT scope, id, metadata->>'text', embedding <=> embedding FROM "+
				"public.runloom_vectors LIMIT 0",
		)
		if err != nil {
			return errVector
		}
		return rows.Close()
	case "qdrant":
		var result struct{ Status string }
		if e.vectorHTTP(ctx, c, "GET", "/collections/"+c.Database, nil, &result) == nil &&
			result.Status == "ok" {
			return nil
		}
	case "pinecone":
		var result struct{ Dimension int }
		if e.vectorHTTP(
			ctx,
			c,
			"POST",
			"/describe_index_stats",
			map[string]any{},
			&result,
		) == nil &&
			result.Dimension > 0 {
			return nil
		}
	}
	return errVector
}

type vectorMetadata struct {
	Scope  string `json:"runloom_scope"`
	Text   string `json:"text"`
	Source string `json:"source"`
}

func (e Executor) Search(
	ctx context.Context,
	c Connection,
	scope string,
	embedding []float64,
	filter map[string]string,
	limit int,
) ([]Passage, error) {
	if !c.vectorReady() || scope == "" || len(embedding) == 0 || len(embedding) > 8192 ||
		limit < 1 ||
		limit > 10 {
		return nil, errVector
	}
	norm := 0.0
	for _, v := range embedding {
		norm += v * v
	}
	if norm == 0 || math.IsInf(norm, 0) || math.IsNaN(norm) {
		return nil, errVector
	}
	matches := []Passage{}
	add := func(m vectorMetadata, score float64) {
		if m.Scope != scope || len(matches) >= limit || strings.TrimSpace(m.Text) == "" ||
			len(m.Text) > 8192 ||
			len(m.Source) > 512 {
			return
		}
		matches = append(matches, Passage{m.Source, m.Text, score})
	}
	fields := map[string]string{}
	for k, v := range filter {
		fields[k] = v
	}
	fields["runloom_scope"] = scope
	switch c.Provider {
	case "pgvector":
		c.Provider = "postgres"
		db, err := e.openSQL(c)
		if err != nil {
			return nil, errVector
		}
		defer db.Close()
		vec, _ := json.Marshal(embedding)
		meta, _ := json.Marshal(fields)
		rows, err := db.QueryContext(
			ctx,
			`SELECT metadata->>'runloom_scope',metadata->>'text',`+
				`coalesce(metadata->>'source',''),1-(embedding <=> $1::vector) FROM `+
				`public.runloom_vectors WHERE scope=$2 AND metadata @> $3::jsonb ORDER BY `+
				`embedding <=> $1::vector LIMIT $4`,
			string(vec),
			scope,
			string(meta),
			limit,
		)
		if err != nil {
			return nil, errVector
		}
		defer rows.Close()
		for rows.Next() {
			var m vectorMetadata
			var score float64
			if rows.Scan(&m.Scope, &m.Text, &m.Source, &score) != nil {
				return nil, errVector
			}
			add(m, score)
		}
		if rows.Err() != nil {
			return nil, errVector
		}
	case "pinecone":
		var result struct {
			Matches []struct {
				Score    float64
				Metadata vectorMetadata
			}
		}
		body := map[string]any{
			"namespace":       scope,
			"vector":          embedding,
			"filter":          fields,
			"topK":            limit,
			"includeMetadata": true,
		}
		if e.vectorHTTP(ctx, c, "POST", "/query", body, &result) != nil || result.Matches == nil {
			return nil, errVector
		}
		for _, hit := range result.Matches {
			add(hit.Metadata, hit.Score)
		}
	case "qdrant":
		must := []any{}
		for k, v := range fields {
			must = append(must, map[string]any{"key": k, "match": map[string]string{"value": v}})
		}
		var result struct {
			Result struct {
				Points []struct {
					Score   float64
					Payload vectorMetadata
				}
			}
		}
		body := map[string]any{
			"query":        embedding,
			"filter":       map[string]any{"must": must},
			"limit":        limit,
			"with_payload": true,
		}
		if e.vectorHTTP(
			ctx,
			c,
			"POST",
			"/collections/"+c.Database+"/points/query",
			body,
			&result,
		) != nil ||
			result.Result.Points == nil {
			return nil, errVector
		}
		for _, hit := range result.Result.Points {
			add(hit.Payload, hit.Score)
		}
	}
	return matches, nil
}
