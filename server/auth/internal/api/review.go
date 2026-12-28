package api

import (
	"errors"
	"net/http"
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
	if r.PathValue("org") != "" && r.Method != http.MethodGet && op != "preview" &&
		!g.requireStepUp(w, r, "roleManagement") {
		return
	}
	var rows []access.ReviewMember
	switch {
	case r.Method == http.MethodGet:
		op = "list"
	case r.Method == http.MethodDelete:
		op = "remove"
		rows = []access.ReviewMember{{Email: strings.ToLower(r.PathValue("email"))}}
	case r.Method == http.MethodPost && (op == "add" || op == "update"):
		var body struct {
			Email      string                `json:"email"`
			Routing    *access.ReviewRouting `json:"routing"`
			Role       string                `json:"role"`
			Group      string                `json:"group"`
			Additional []string              `json:"additional_groups"`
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
		member.AdditionalGroups = body.Additional
		member.Routing = body.Routing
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
	var groups []access.ReviewGroup
	studioOrg, team := r.PathValue("org"), r.PathValue("team")
	studioRoles := map[string]string{}
	apply := func(s *access.State) error {
		var err error
		members, changes, err = access.ManageReview(s, principal(r), studioOrg, team, op, rows)
		if err != nil || op != "list" {
			return err
		}
		org, _ := access.TeamRole(*s, team, principal(r).ID)
		o := s.Orgs[org]
		t := o.Teams[team]
		groups = t.ReviewGroupList(studioOrg != "")
		if studioOrg != "" {
			for _, member := range members {
				if access.IsOrgAdmin(o.Members[member.Email].Role) {
					studioRoles[member.Email] = "admin"
				} else if role := t.Members[member.Email].Role; role != "" {
					studioRoles[member.Email] = role
				}
			}
		}
		return nil
	}
	var err error
	if op == "list" || op == "preview" {
		var s access.State
		s, _, err = g.Directory.Repo.Module("identity").ReadOwned(r.Context())
		if err == nil {
			err = apply(&s)
		}
	} else {
		err = g.Directory.Update(r.Context(), apply)
	}
	if err != nil {
		accessError(w, err)
		return
	}
	result := map[string]any{"members": members, "changes": changes}
	if op == "list" {
		result["groups"] = groups
		if studioOrg != "" {
			result["studio_roles"] = studioRoles
		}
	}
	writeJSON(w, 200, result)
}

func (g *Gateway) changeReviewGroup(w http.ResponseWriter, r *http.Request) {
	if !g.requireStepUp(w, r, "roleManagement") {
		return
	}
	var body struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Archived *bool  `json:"archived"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, 400, err)
		return
	}
	if (r.Method == http.MethodPatch) != (body.ID != "") {
		writeError(w, 400, errors.New("only updates require a group ID"))
		return
	}
	var group access.ReviewGroup
	err := g.Directory.Update(r.Context(), func(s *access.State) error {
		var err error
		group, err = access.ChangeReviewGroup(
			s,
			principal(r),
			r.PathValue("org"),
			r.PathValue("team"),
			body.ID,
			body.Name,
			body.Archived,
		)
		return err
	})
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, group)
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
	for _, group := range s.Orgs[org].Teams[team].ReviewGroupList(false) {
		groups = append(groups, group.ID)
	}
	writeJSON(w, 200, groups)
}
