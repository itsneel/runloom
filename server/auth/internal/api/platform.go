package api

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/itsneel/runloom/auth/internal/access"
)

//go:embed platform.openapi.json
var platformOpenAPI []byte

type ServiceStatus struct {
	Service   string `json:"service"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
	LatencyMS int64  `json:"latency_ms"`
}

func (g *Gateway) registerPlatformRoutes() {
	g.management.HandleFunc("GET /api/v1/platform/organizations", g.platformOrganizations)
	g.management.HandleFunc(
		"POST /api/v1/platform/organizations/{org}/deletion",
		g.deleteOrganization,
	)
	g.management.HandleFunc("POST /api/v1/platform/organizations", g.provisionOrganization)
	g.management.HandleFunc("GET /api/v1/platform/staff", g.platformStaff)
	g.management.HandleFunc("PUT /api/v1/platform/staff", g.platformSetRole)
	g.management.HandleFunc("GET /api/v1/platform/audit", g.platformAudit)
	g.management.HandleFunc("GET /api/v1/platform/health", g.platformHealth)
	g.management.HandleFunc("GET /api/v1/platform/system-workflows", g.systemWorkflows)
	g.management.HandleFunc("GET /api/v1/platform/system-workflows/{team}/runs", g.systemWorkflows)
	g.management.HandleFunc("GET /api/v1/platform/organization-settings", g.organizationSettings)
	g.management.HandleFunc("PUT /api/v1/platform/organization-settings", g.organizationSettings)
	g.management.HandleFunc(
		"GET /api/v1/platform/organizations/{org}/child-limit",
		g.organizationChildLimit,
	)
	g.management.HandleFunc(
		"PUT /api/v1/platform/organizations/{org}/child-limit",
		g.organizationChildLimit,
	)
	g.management.HandleFunc(
		"DELETE /api/v1/platform/organizations/{org}/child-limit",
		g.organizationChildLimit,
	)
}

func (g *Gateway) platformState(
	w http.ResponseWriter,
	r *http.Request,
	permission string,
) (access.State, bool) {
	// No role cache: revocation takes effect on the next request.
	s, _, err := g.Directory.Repo.Module("identity").ReadOwned(r.Context())
	if err != nil {
		writeError(w, 503, fmt.Errorf("directory unavailable"))
		return s, false
	}
	if permission != "" && !access.HasPlatformPermission(s, principal(r).ID, permission) {
		accessError(w, access.ErrForbidden)
		return s, false
	}
	return s, true
}

func (g *Gateway) platformAuthenticated(ctx context.Context, token, subject string) bool {
	if g.PlatformVerifier == nil {
		return false
	}
	verified, err := g.PlatformVerifier.Verify(ctx, token)
	return err == nil && verified.ID == subject
}

// Discovery may offer MFA to the directly mapped first administrator. Only a
// fresh, independently verified token can create an assignment or use it.
func (g *Gateway) platformMe(
	ctx context.Context, w http.ResponseWriter, token string, user access.User, s access.State,
) {
	role := s.PlatformRoles[user.ID]
	mapped := false
	var err error
	if s.KeycloakBootstrapOpen() && g.HasBootstrapRole != nil && g.PlatformVerifier != nil {
		mapped, err = g.HasBootstrapRole(ctx, user.ID, g.Config.ClientID)
		if err != nil {
			writeError(w, 503, fmt.Errorf("platform setup unavailable"))
			return
		}
	}
	if (role != "" || mapped) && !g.platformAuthenticated(ctx, token, user.ID) {
		writeJSON(w, 200, map[string]any{
			"role": role, "permissions": []string{}, "step_up_acr": access.PlatformACR(),
		})
		return
	}
	if mapped {
		if err = g.Directory.BootstrapMappedPlatformAdmin(ctx, user); err != nil {
			if errors.Is(err, access.ErrForbidden) {
				accessError(w, err)
				return
			}
			writeError(w, 503, fmt.Errorf("platform setup unavailable"))
			return
		}
		// A concurrent bootstrap may have won the assignment.
		s, _, err = g.Directory.Repo.Module("identity").ReadOwned(ctx)
		if err != nil {
			writeError(w, 503, fmt.Errorf("directory unavailable"))
			return
		}
		role = s.PlatformRoles[user.ID]
	}
	identity := map[string]any{"role": role, "permissions": access.PlatformPermissions(role)}
	if role == access.PlatformAdmin && g.PurgeOrganization != nil {
		identity["organization_deletion_enabled"] = true
	}
	writeJSON(w, 200, identity)
}

func platformPage[T any](w http.ResponseWriter, r *http.Request, items []T) {
	offset, limit := 0, 50
	var err error
	if v := r.URL.Query().Get("offset"); v != "" {
		offset, err = strconv.Atoi(v)
	}
	if err != nil || offset < 0 {
		writeError(w, 400, fmt.Errorf("invalid offset"))
		return
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		limit, err = strconv.Atoi(v)
	}
	if err != nil || limit < 1 || limit > 100 {
		writeError(w, 400, fmt.Errorf("limit must be between 1 and 100"))
		return
	}
	total := len(items)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	writeJSON(
		w,
		200,
		map[string]any{
			"items":  items[offset:end],
			"total":  total,
			"offset": offset,
			"limit":  limit,
		},
	)
}

func (g *Gateway) platformOrganizations(w http.ResponseWriter, r *http.Request) {
	s, ok := g.platformState(w, r, "platform.organizations.read")
	if !ok {
		return
	}
	type metadata struct {
		Descendants int                             `json:"deletion_child_count,omitempty"`
		CanDelete   bool                            `json:"can_delete,omitempty"`
		Pending     bool                            `json:"deletion_pending,omitempty"`
		Running     bool                            `json:"deletion_running,omitempty"`
		ID          string                          `json:"id"`
		Name        string                          `json:"name"`
		Teams       int                             `json:"team_count"`
		Members     int                             `json:"member_count"`
		ParentID    string                          `json:"parent_id,omitempty"`
		Children    int                             `json:"child_count"`
		ChildLimit  *access.OrganizationChildPolicy `json:"child_limit,omitempty"`
	}
	items := []metadata{}
	counts := map[string]int{}
	for _, org := range s.Orgs {
		if org.ParentID != "" {
			counts[org.ParentID]++
		}
	}
	for _, org := range s.Orgs {
		item := metadata{
			ID:       org.ID,
			Name:     org.Name,
			Teams:    len(org.Teams),
			Members:  len(org.Members),
			ParentID: org.ParentID,
			Children: counts[org.ID],
		}
		if org.ParentID == "" {
			policy, _ := access.ChildOrganizationPolicy(s, org.ID)
			item.ChildLimit = &policy
		}
		if g.PurgeOrganization != nil && s.PlatformRoles[principal(r).ID] == access.PlatformAdmin {
			item.Descendants, item.CanDelete = s.CanDeleteOrganization(org.ID)
		}
		items = append(items, item)
	}
	if s.PlatformRoles[principal(r).ID] == access.PlatformAdmin {
		g.mu.Lock()
		for id, job := range s.Deletions {
			if len(job.Organizations) == 0 {
				continue
			}
			items = append(
				items,
				metadata{
					ID:          id,
					Name:        job.Name,
					Descendants: len(job.Organizations) - 1,
					Pending:     true,
					CanDelete:   g.PurgeOrganization != nil,
					ParentID:    job.Organizations[0].ParentID,
					Running:     g.purges[id] != nil,
				},
			)
		}
		g.mu.Unlock()
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	platformPage(w, r, items)
}

func (g *Gateway) platformStaff(w http.ResponseWriter, r *http.Request) {
	s, ok := g.platformState(w, r, "platform.staff.manage")
	if !ok {
		return
	}
	type member struct {
		access.User
		Role string `json:"role"`
	}
	items := []member{}
	for id, role := range s.PlatformRoles {
		items = append(items, member{s.Users[id], role})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	platformPage(w, r, items)
}

func (g *Gateway) platformSetRole(w http.ResponseWriter, r *http.Request) {
	if _, ok := g.platformState(w, r, "platform.staff.manage"); !ok {
		return
	}
	var input struct {
		Email  string `json:"email"`
		Role   string `json:"role"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, 400, err)
		return
	}
	if err := g.Directory.SetPlatformRole(
		r.Context(),
		principal(r),
		input.Email,
		input.Role,
		input.Reason,
	); err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}

func (g *Gateway) platformAudit(w http.ResponseWriter, r *http.Request) {
	s, ok := g.platformState(w, r, "platform.audit.read")
	if !ok {
		return
	}
	items := []access.PlatformEvent{}
	for i := len(s.PlatformEvents) - 1; i >= 0; i-- {
		items = append(items, s.PlatformEvents[i])
	}
	platformPage(w, r, items)
}

func (g *Gateway) platformHealth(w http.ResponseWriter, r *http.Request) {
	if _, ok := g.platformState(w, r, "platform.health.read"); !ok {
		return
	}
	items := []ServiceStatus{
		{Service: "auth", Status: "healthy", Detail: "Identity database responded"},
	}
	if g.PlatformHealth != nil {
		items = append(items, g.PlatformHealth(r.Context())...)
	}
	writeJSON(
		w,
		200,
		map[string]any{"items": items, "checked_at": time.Now().UTC().Format(time.RFC3339Nano)},
	)
}
