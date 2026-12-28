package api

import (
	"net/http"

	"github.com/itsneel/runloom/auth/internal/access"
)

func (g *Gateway) teamCandidates(w http.ResponseWriter, r *http.Request) {
	s, _, err := g.Directory.Repo.Module("identity").ReadOwned(r.Context())
	if err != nil {
		accessError(w, err)
		return
	}
	emails, err := access.TeamCandidates(
		s,
		r.PathValue("org"),
		r.PathValue("team"),
		principal(r).ID,
	)
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"emails": emails})
}

func (g *Gateway) addTeamMembers(w http.ResponseWriter, r *http.Request) {
	if !g.requireStepUp(w, r, "roleManagement") {
		return
	}
	var body struct {
		Emails []string `json:"emails"`
		Role   string   `json:"role"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, 400, err)
		return
	}
	added, err := g.Directory.AddTeamMembers(
		r.Context(),
		principal(r),
		r.PathValue("org"),
		r.PathValue("team"),
		body.Emails,
		body.Role,
	)
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]int{"added": added})
}
