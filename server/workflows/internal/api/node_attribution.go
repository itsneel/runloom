package api

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type attributionUsersKey struct{}

func actorDisplayName(r *http.Request) string {
	u, _ := r.Context().Value(principalKey{}).(access.User)
	if u.Name != "" {
		return u.Name
	}
	return u.Email
}

func (s *Server) nodeAttribution(w http.ResponseWriter, r *http.Request) {
	version := 0
	if v := r.URL.Query().Get("version"); v != "" {
		var err error
		version, err = strconv.Atoi(v)
		if err != nil || version < 0 {
			writeError(w, 422, fmt.Errorf("invalid workflow version"))
			return
		}
	}
	id := r.PathValue("id")
	d, err := s.modules.Catalog.Get(id, &version)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	history, err := s.modules.Catalog.NodeHistory(r.Context(), id, version)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	out := make(map[string]store.NodeAttribution, len(history))
	users, _ := r.Context().Value(attributionUsersKey{}).(map[string]access.User)
	resolve := func(stamp *store.NodeStamp) {
		if stamp == nil || stamp.Name != "" {
			return
		}
		u := users[stamp.Actor]
		stamp.Name = u.Name
		if stamp.Name == "" {
			stamp.Name = u.Email
		}
	}
	for id, rec := range history {
		resolve(&rec.Created)
		resolve(rec.Updated)
		out[id] = rec.NodeAttribution
	}
	// Legacy snapshots, or ambiguous IDs in an unfinished draft, may lack a
	// stamp. Distinguish these saved nodes from the browser's unsaved additions.
	ensureSaved := func(key string) {
		if _, ok := out[key]; !ok {
			out[key] = store.NodeAttribution{}
		}
	}
	ensureSaved("@trigger")
	if d.Layout != nil {
		for _, note := range d.Layout.Notes {
			ensureSaved("@note:" + note.ID)
		}
		for _, section := range d.Layout.Sections {
			ensureSaved("@section:" + section.ID)
		}
	}
	for _, h := range d.SignalHandlers {
		ensureSaved("@handler:" + h.ID)
	}
	var visit func([]model.Step)
	visit = func(steps []model.Step) {
		for _, step := range steps {
			ensureSaved(step.ID)
			visit(step.Then)
			visit(step.Else)
			for _, branch := range step.Branches {
				visit(branch.Steps)
			}
		}
	}
	visit(model.ExecutionSteps(d))

	writeJSON(w, 200, out)
}
