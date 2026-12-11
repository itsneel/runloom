package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/itsneel/runloom/auth/internal/access"
)

func (g *Gateway) reviewMe(w http.ResponseWriter, r *http.Request) {
	u := principal(r)
	if err := g.Directory.BindReview(r.Context(), u); err != nil {
		accessError(w, err)
		return
	}
	s, _, err := g.Directory.Repo.Module("identity").ReadOwned(r.Context())
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"teams": access.ReviewTeams(s, u), "subject": u.ID, "user": u})
}
func (g *Gateway) reviewMembers(w http.ResponseWriter, r *http.Request) {
	op := r.PathValue("operation")
	var rows []access.ReviewMember
	switch {
	case r.Method == http.MethodGet:
		op = "list"
	case r.Method == http.MethodDelete:
		op = "remove"
		rows = []access.ReviewMember{{Email: strings.ToLower(r.PathValue("email"))}}
	case r.Method == http.MethodPost && op == "add":
		var body struct {
			Email string `json:"email"`
			Role  string `json:"role"`
			Group string `json:"group"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			writeError(w, 400, err)
			return
		}
		member, err := access.NewReviewMember(body.Email, body.Role, body.Group)
		if err != nil {
			accessError(w, err)
			return
		}
		rows = []access.ReviewMember{member}
	default:
		if op != "preview" && op != "import" {
			http.NotFound(w, r)
			return
		}
		var b struct {
			CSV string `json:"csv"`
		}
		if err := decodeJSON(w, r, &b); err != nil {
			writeError(w, 400, err)
			return
		}
		var err error
		rows, err = access.ParseReviewCSV(b.CSV)
		if err != nil {
			accessError(w, err)
			return
		}
	}
	var members []access.ReviewMember
	var changes []access.ReviewChange
	err := g.Directory.Update(r.Context(), func(s *access.State) error {
		var err error
		members, changes, err = access.ManageReview(s, principal(r), r.PathValue("team"), op, rows)
		return err
	})
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"members": members, "changes": changes})
}

// Only group names are needed for authoring. Roster emails stay on the management route.
func (g *Gateway) authoringReviewGroups(w http.ResponseWriter, r *http.Request) {
	s, _, err := g.Directory.Repo.Module("identity").ReadOwned(r.Context())
	if err != nil {
		accessError(w, err)
		return
	}
	team := r.PathValue("team")
	org, role := access.TeamRole(s, team, principal(r).ID)
	if org != r.PathValue("org") || (role != "admin" && role != "editor") {
		accessError(w, access.ErrForbidden)
		return
	}
	groups := []string{}
	seen := map[string]bool{}
	for _, member := range s.Orgs[org].Teams[team].Reviewers {
		if !member.Disabled && member.Group != "" && !seen[member.Group] {
			seen[member.Group] = true
			groups = append(groups, member.Group)
		}
	}
	sort.Strings(groups)
	writeJSON(w, 200, groups)
}
