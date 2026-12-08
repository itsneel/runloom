package api

import (
	"github.com/itsneel/runloom/auth/internal/access"
	"net/http"
	"strings"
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
	writeJSON(w, 200, map[string]any{"teams": access.ReviewTeams(s, u), "subject": u.ID})
}
func (g *Gateway) reviewMembers(w http.ResponseWriter, r *http.Request) {
	op := r.PathValue("operation")
	var rows []access.ReviewMember
	switch r.Method {
	case "GET":
		op = "list"
	case "DELETE":
		op = "remove"
		rows = []access.ReviewMember{{Email: strings.ToLower(r.PathValue("email"))}}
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
