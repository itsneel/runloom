package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/configaccess"
	"github.com/itsneel/runloom/workflows/internal/knowledge"
)

func (g *Gateway) knowledge(
	w http.ResponseWriter,
	r *http.Request,
	stored access.StoredConnection,
	role string,
) {
	action := r.PathValue("action")
	team, id, org := r.PathValue("team"), r.PathValue("connection"), r.PathValue("org")
	actor := principal(r).ID
	if grant, ok := configaccess.Current(r.Context()); ok && grant.Machine {
		accessError(w, access.ErrForbidden)
		return
	}
	if action == "documents" {
		docs := []access.KnowledgeDocument{}
		for _, doc := range stored.Documents {
			docs = append(docs, doc)
		}
		slices.SortFunc(
			docs,
			func(a, b access.KnowledgeDocument) int { return strings.Compare(a.Name, b.Name) },
		)
		writeJSON(w, 200, map[string]any{"items": docs})
		return
	}
	if role != "admin" {
		accessError(w, access.ErrForbidden)
		return
	}
	if action != "index" && action != "remove-document" {
		http.NotFound(w, r)
		return
	}
	var input struct {
		Name string `json:"name"`
		Text string `json:"text"`
		ID   string `json:"id"`
	}
	if decodeJSON(w, r, &input) != nil {
		writeError(w, 400, errors.New("invalid document"))
		return
	}
	var chunks []string
	doc := access.KnowledgeDocument{ID: input.ID}
	if action == "index" {
		chunks = knowledge.Split(input.Text)
		name := strings.TrimSpace(input.Name)
		if !stored.Connection.Enabled || name == "" || len(name) > 120 || len(chunks) == 0 ||
			len(chunks) > 64 {
			writeError(
				w,
				400,
				errors.New(
					"use an enabled connection, a name up to 120 bytes and plain text up "+
						"to 64000 bytes",
				),
			)
			return
		}
		doc = access.KnowledgeDocument{
			ID:      uuid.NewString(),
			Name:    name,
			Count:   len(chunks),
			State:   "indexing",
			Updated: time.Now().UTC(),
		}
	}
	key := team + "/" + id
	// Never hold a directory transaction over a network call. Only ready
	// documents are visible, including during cleanup or an API restart.
	err := g.Directory.UpdateModule(r.Context(), "secrets", func(s *access.State) error {
		actual, current := access.TeamRole(*s, team, actor)
		if actual != org || current != "admin" {
			return access.ErrForbidden
		}
		entry := s.Connections[key]
		if entry.TeamID != team || !entry.Connection.Vector() ||
			entry.Connection.UpdatedAt != stored.Connection.UpdatedAt {
			return access.ErrNotFound
		}
		if action == "index" {
			if len(entry.Documents) >= 100 {
				return &access.ValidationError{
					Message: "remove a document before adding another (limit 100)",
				}
			}
			for _, existing := range entry.Documents {
				if strings.EqualFold(doc.Name, existing.Name) {
					return &access.ValidationError{Message: "choose a different document name"}
				}
			}
			if entry.Documents == nil {
				entry.Documents = map[string]access.KnowledgeDocument{}
			}
		} else {
			existing, ok := entry.Documents[input.ID]
			if !ok {
				return access.ErrNotFound
			}
			if existing.State == "indexing" && time.Since(existing.Updated) < 2*time.Minute {
				return &access.ValidationError{Message: "indexing is in progress"}
			}
			doc = existing
			doc.State = "removing"
			doc.Updated = time.Now().UTC()
		}
		entry.Documents[doc.ID] = doc
		s.Connections[key] = entry
		s.Events = append(
			s.Events,
			access.Event{
				OrgID:     org,
				Actor:     actor,
				Action:    "knowledge." + action,
				Target:    key + "/" + doc.ID,
				CreatedAt: doc.Updated.Format(time.RFC3339Nano),
			},
		)
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	opErr := knowledge.Change(ctx, g.Secrets, team, id, doc, chunks)
	finish, stop := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer stop()
	err = g.Directory.UpdateModule(finish, "secrets", func(s *access.State) error {
		entry := s.Connections[key]
		cur, ok := entry.Documents[doc.ID]
		if !ok || !cur.Updated.Equal(doc.Updated) || cur.State != doc.State {
			return access.ErrNotFound
		}
		if opErr == nil && action == "remove-document" {
			delete(entry.Documents, doc.ID)
		} else {
			cur.State = "ready"
			if opErr != nil {
				cur.State = "cleanup-required"
			}
			entry.Documents[doc.ID] = cur
		}
		s.Connections[key] = entry
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	if opErr != nil {
		writeError(
			w,
			502,
			errors.New(
				"document unavailable. Check the knowledge-openai secret and vector "+
					"permissions, then retry removal before reindexing",
			),
		)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
