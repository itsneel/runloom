package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/itsneel/runloom/auth/internal/access"
	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
)

func (g *Gateway) organizationCreation(w http.ResponseWriter, r *http.Request) {
	s, _, err := g.Directory.Repo.Read(r.Context())
	if err != nil {
		writeError(w, 503, fmt.Errorf("organization directory unavailable"))
		return
	}
	u := principal(r)
	parents := []access.OrganizationSummary{}
	policy := access.OrganizationCreationPolicy(s)
	canRoot := access.CanCreateRootOrganization(s, u) &&
		(policy == access.CreationOpen || g.platformSession(r))
	limit := access.ChildOrganizationLimit(s)
	if id := r.URL.Query().Get("organization_id"); id != "" {
		if access.OrgRole(s, id, u.ID) == "" {
			accessError(w, access.ErrForbidden)
			return
		}
		root := s.Orgs[id]
		if root.ParentID != "" {
			root = s.Orgs[root.ParentID]
		}
		limit = access.OrganizationChildLimit(s, root.ID)
		if root.ID != "" && root.ParentID == "" &&
			access.IsOrgAdmin(access.OrgRole(s, root.ID, u.ID)) &&
			policy != access.CreationLocked && access.HasChildCapacity(s, root.ID) {
			parents = append(parents, access.OrganizationSummary{ID: root.ID, Name: root.Name})
		}
	}
	writeJSON(
		w,
		200,
		map[string]any{
			"can_create":      canRoot || len(parents) > 0,
			"can_create_root": canRoot,
			"creation_policy": policy,
			"max_children":    limit,
			"parents":         parents,
		},
	)
}

func (g *Gateway) organizationHierarchy(w http.ResponseWriter, r *http.Request) {
	s, _, err := g.Directory.Repo.Read(r.Context())
	if err != nil {
		writeError(w, 503, fmt.Errorf("organization directory unavailable"))
		return
	}
	hierarchy, err := access.Hierarchy(s, principal(r).ID, r.PathValue("org"))
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, hierarchy)
}

func (g *Gateway) renameOrganization(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, 400, err)
		return
	}
	if err := g.Directory.RenameOrganization(
		r.Context(),
		principal(r),
		r.PathValue("org"),
		body.Name,
	); err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}

func (g *Gateway) organizationSettings(w http.ResponseWriter, r *http.Request) {
	s, ok := g.platformState(w, r, "platform.organizations.configure")
	if !ok {
		return
	}
	if r.Method == "PUT" {
		var body struct {
			MaxChildren *int            `json:"max_children"`
			Policy      json.RawMessage `json:"creation_policy"`
		}
		if err := decodeJSON(w, r, &body); err != nil {
			writeError(w, 400, err)
			return
		}
		if body.MaxChildren == nil {
			writeError(w, 400, fmt.Errorf("max_children is required"))
			return
		}
		var policy *string
		if body.Policy != nil {
			policy = new(string)
			if err := json.Unmarshal(body.Policy, policy); err != nil {
				writeError(w, 400, fmt.Errorf("creation_policy must be a string"))
				return
			}
		}
		if err := g.Directory.SetOrganizationSettings(
			r.Context(), principal(r), *body.MaxChildren, policy,
		); err != nil {
			accessError(w, err)
			return
		}
		s, ok = g.platformState(w, r, "platform.organizations.configure")
		if !ok {
			return
		}
	}
	writeJSON(w, 200, map[string]any{
		"max_children": access.ChildOrganizationLimit(s), "maximum": 10,
		"creation_policy": access.OrganizationCreationPolicy(s),
	})
}

// The Studio endpoint also needs platform assurance when it uses the
// administrator exception to the restricted policy.
func (g *Gateway) platformSession(r *http.Request) bool {
	if g.PlatformVerifier == nil {
		return false
	}
	token, err := runloomauth.Bearer(r)
	if err != nil {
		return false
	}
	verified, err := g.PlatformVerifier.Verify(r.Context(), token)
	return err == nil && verified.ID == principal(r).ID
}

func (g *Gateway) provisionOrganization(w http.ResponseWriter, r *http.Request) {
	if _, ok := g.platformState(w, r, "platform.organizations.configure"); !ok {
		return
	}
	var body struct {
		Name       string `json:"name"`
		OwnerEmail string `json:"owner_email"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, 400, err)
		return
	}
	id, err := g.Directory.ProvisionOrganization(
		r.Context(),
		principal(r),
		body.Name,
		body.OwnerEmail,
	)
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 201, map[string]string{"id": id})
}
