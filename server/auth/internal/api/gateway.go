package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/config"
	"github.com/itsneel/runloom/auth/internal/consumer"
	"github.com/itsneel/runloom/auth/internal/store"
	runloomauth "github.com/itsneel/runloom/sdk/go-auth"
)

type (
	principalKey struct{}
	TeamOpener   func(context.Context, string) (store.Backend, error)
	tenantServer struct{ backend store.Backend }
	Gateway      struct {
		Directory          *access.Directory
		Verifier           access.Verifier
		StepUpVerifier     access.Verifier
		PlatformVerifier   access.Verifier
		HasBootstrapRole   func(ctx context.Context, subject, studioClient string) (bool, error)
		Config             access.Config
		OpenTeam           TeamOpener
		ConsumerVerifier   consumer.Verifier
		ConsumerProvider   consumer.Provider
		tokenURL           string
		tokenSlots         chan struct{}
		OrganizationEvents func(context.Context, string) ([]access.Event, error)
		PlatformHealth     func(context.Context) []ServiceStatus
		PurgeOrganization  func(context.Context, access.OrganizationTarget) error
		DeletionSweepDelay time.Duration
		purges             map[string]context.CancelFunc
		purgeTasks         sync.WaitGroup
		SystemWorkflows    func(context.Context, SystemQuery, any) error
		management         *http.ServeMux
		mu                 sync.Mutex
		teams              map[string]tenantServer
		closed             bool
	}
)

func NewServiceGateway(
	d *access.Directory,
	v access.Verifier,
	c access.Config,
	open TeamOpener,
) *Gateway {
	g := &Gateway{
		Directory:  d,
		tokenURL:   config.Value("RUNLOOM_CONSUMER_TOKEN_URL"),
		tokenSlots: make(chan struct{}, 16),
		Verifier:   v,
		Config:     c,
		OpenTeam:   open,
		teams:      map[string]tenantServer{},
	}
	g.management = http.NewServeMux()
	g.registerPlatformRoutes()
	g.management.HandleFunc("GET /api/v1/studio/mcp/access/status", g.mcpStatus)
	g.management.HandleFunc("PUT /api/v1/studio/mcp/access/enabled", g.mcpEnable)
	g.management.HandleFunc("POST /api/v1/studio/mcp/access/connections", g.mcpCreate)
	g.management.HandleFunc("DELETE /api/v1/studio/mcp/access/connections/{id}", g.mcpRevoke)
	g.management.HandleFunc("GET /api/v1/review/me", g.reviewMe)
	for _, route := range []string{
		"GET /api/v1/review/teams/{team}/members",
		"POST /api/v1/review/teams/{team}/members/{operation}",
		"DELETE /api/v1/review/teams/{team}/members/{email}",
	} {
		g.management.HandleFunc(route, g.reviewMembers)
	}
	g.management.HandleFunc("GET /api/v1/studio/me", g.me)
	g.management.HandleFunc("POST /api/v1/studio/orgs", g.createOrg)
	g.management.HandleFunc("GET /api/v1/studio/orgs/creation", g.organizationCreation)
	g.management.HandleFunc("GET /api/v1/studio/orgs/{org}/hierarchy", g.organizationHierarchy)
	g.management.HandleFunc("PATCH /api/v1/studio/orgs/{org}", g.renameOrganization)
	g.management.HandleFunc("PATCH /api/v1/studio/orgs/{org}/teams/{team}", g.renameTeam)
	g.management.HandleFunc("POST /api/v1/studio/orgs/{org}/teams", g.createTeam)
	g.management.HandleFunc("GET /api/v1/studio/orgs/{org}/members", g.members)
	g.management.HandleFunc("POST /api/v1/studio/orgs/{org}/members", g.setMember)
	g.management.HandleFunc("DELETE /api/v1/studio/orgs/{org}/members/{email}", g.removeMember)
	g.management.HandleFunc("GET /api/v1/studio/orgs/{org}/teams/{team}/members", g.members)
	g.management.HandleFunc(
		"GET /api/v1/studio/orgs/{org}/teams/{team}/review-groups",
		g.authoringReviewGroups,
	)
	g.management.HandleFunc(
		"POST /api/v1/studio/orgs/{org}/teams/{team}/review-groups",
		g.changeReviewGroup,
	)
	g.management.HandleFunc(
		"PATCH /api/v1/studio/orgs/{org}/teams/{team}/review-groups",
		g.changeReviewGroup,
	)
	g.management.HandleFunc(
		"GET /api/v1/studio/orgs/{org}/teams/{team}/review-members",
		g.reviewMembers,
	)
	g.management.HandleFunc(
		"POST /api/v1/studio/orgs/{org}/teams/{team}/review-members/{operation}",
		g.reviewMembers,
	)
	g.management.HandleFunc(
		"DELETE /api/v1/studio/orgs/{org}/teams/{team}/review-members/{email}",
		g.reviewMembers,
	)
	g.management.HandleFunc(
		"GET /api/v1/studio/orgs/{org}/teams/{team}/member-candidates",
		g.teamCandidates,
	)
	g.management.HandleFunc(
		"POST /api/v1/studio/orgs/{org}/teams/{team}/members/bulk",
		g.addTeamMembers,
	)
	g.management.HandleFunc("POST /api/v1/studio/orgs/{org}/teams/{team}/members", g.setMember)
	g.management.HandleFunc(
		"DELETE /api/v1/studio/orgs/{org}/teams/{team}/members/{email}",
		g.removeMember,
	)
	g.management.HandleFunc("GET /api/v1/studio/orgs/{org}/audit", g.orgAudit)
	g.management.HandleFunc(
		"GET /api/v1/studio/orgs/{org}/teams/{team}/service-accounts",
		g.serviceAccounts,
	)
	g.management.HandleFunc(
		"POST /api/v1/studio/orgs/{org}/teams/{team}/service-accounts",
		g.serviceAccounts,
	)
	g.management.HandleFunc(
		"PUT /api/v1/studio/orgs/{org}/teams/{team}/service-accounts/{account}",
		g.serviceAccounts,
	)
	g.management.HandleFunc(
		"POST /api/v1/studio/orgs/{org}/teams/{team}/service-accounts/{account}/{action}",
		g.serviceAccounts,
	)

	return g
}

func (g *Gateway) Close() {
	g.mu.Lock()
	g.closed = true
	for _, cancel := range g.purges {
		cancel()
	}
	g.mu.Unlock()
	g.purgeTasks.Wait()
	for _, t := range g.teams {
		_ = t.backend.Close(context.Background())
	}
}

func (g *Gateway) tenant(ctx context.Context, id string) (tenantServer, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return tenantServer{}, fmt.Errorf("server closed")
	}
	if t, ok := g.teams[id]; ok {
		return t, nil
	}
	b, err := g.OpenTeam(ctx, id)
	if err != nil {
		return tenantServer{}, err
	}
	t := tenantServer{backend: b}
	g.teams[id] = t
	return t, nil
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if RouteOwner(r.URL.Path) != "auth" {
		writeError(w, 404, fmt.Errorf("route not owned by this service"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == "GET" && r.URL.Path == "/api/v1/platform/openapi.json" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(platformOpenAPI)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/v1/auth/config" {
		writeJSON(
			w,
			200,
			map[string]any{
				"url":           g.Config.URL,
				"realm":         g.Config.Realm,
				"clientId":      g.Config.ClientID,
				"googleEnabled": g.Config.GoogleEnabled,
			},
		)
		return
	}
	if r.URL.Path == "/api/v1/oauth/token" {
		g.consumerToken(w, r)
		return
	}
	if r.URL.Path == "/api/v1/mcp/token" && r.Method == "POST" {
		g.exchangeMCP(w, r)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/v1/review/") &&
		!strings.HasPrefix(r.URL.Path, "/api/v1/studio/") &&
		!strings.HasPrefix(r.URL.Path, "/api/v1/platform/") {
		http.NotFound(w, r)
		return
	}
	token, tokenErr := runloomauth.Bearer(r)
	if tokenErr != nil {
		writeError(w, 401, fmt.Errorf("sign in required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	u, err := g.Verifier.Verify(ctx, token)
	if err != nil {
		writeError(w, 401, fmt.Errorf("sign in with a verified email required"))
		return
	}
	ctx = access.WithBearer(ctx, token)
	if strings.HasPrefix(r.URL.Path, "/api/v1/platform/") && r.URL.Path != "/api/v1/platform/me" &&
		!g.platformAuthenticated(ctx, token, u.ID) {
		writeError(w, 403, fmt.Errorf("verify your identity again in the platform console"))
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/v1/review/") {
		g.management.ServeHTTP(w, r.WithContext(context.WithValue(ctx, principalKey{}, u)))
		return
	}
	bound, err := g.Directory.Bind(ctx, u)
	if errors.Is(err, access.ErrForbidden) {
		accessError(w, err)
		return
	}
	if err != nil {
		writeError(w, 503, fmt.Errorf("account directory unavailable"))
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/platform/me" {
		g.platformMe(ctx, w, token, u, bound)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), principalKey{}, u))
	g.management.ServeHTTP(w, r)
}

func principal(
	r *http.Request,
) access.User {
	return r.Context().Value(principalKey{}).(access.User)
}

func (g *Gateway) me(w http.ResponseWriter, r *http.Request) {
	s, _, err := g.Directory.Repo.Read(r.Context())
	if err != nil {
		writeError(w, 503, fmt.Errorf("directory unavailable"))
		return
	}
	writeJSON(w, 200, access.View(s, principal(r)))
}

func (g *Gateway) createOrg(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name     string `json:"name"`
		ParentID string `json:"parent_id"`
	}
	if err := decodeJSON(w, r, &b); err != nil {
		writeError(w, 400, err)
		return
	}
	id, err := g.Directory.CreateStudioOrganization(
		r.Context(), principal(r), b.Name, b.ParentID, b.ParentID == "" && g.platformSession(r),
	)
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 201, map[string]string{"id": id})
}

func (g *Gateway) renameTeam(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, 400, err)
		return
	}
	if err := g.Directory.RenameTeam(
		r.Context(),
		principal(r),
		r.PathValue("org"),
		r.PathValue("team"),
		body.Name,
	); err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}

func (g *Gateway) createTeam(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &b); err != nil {
		writeError(w, 400, err)
		return
	}
	id, err := g.Directory.CreateTeam(r.Context(), principal(r), r.PathValue("org"), b.Name)
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 201, map[string]string{"id": id})
}

func (g *Gateway) members(w http.ResponseWriter, r *http.Request) {
	s, _, err := g.Directory.Repo.Read(r.Context())
	if err != nil {
		writeError(w, 503, fmt.Errorf("directory unavailable"))
		return
	}
	u := principal(r)
	org, team := r.PathValue("org"), r.PathValue("team")
	o, ok := s.Orgs[org]
	if !ok {
		accessError(w, access.ErrNotFound)
		return
	}
	type rosterMember struct {
		access.Member
		Inherited bool `json:"inherited,omitempty"`
	}
	m := map[string]rosterMember{}
	if team == "" {
		if !access.IsOrgAdmin(access.OrgRole(s, org, u.ID)) {
			accessError(w, access.ErrForbidden)
			return
		}
		for email, member := range o.Members {
			m[email] = rosterMember{Member: member}
		}
	} else {
		t, ok := o.Teams[team]
		actualOrg, role := access.TeamRole(s, team, u.ID)
		if !ok || actualOrg != org || (role != "admin" && role != "editor" && role != "viewer") {
			accessError(w, access.ErrForbidden)
			return
		}
		for email, member := range t.Members {
			m[email] = rosterMember{Member: member}
		}
		for email, member := range o.Members {
			if access.IsOrgAdmin(member.Role) && member.UserID != "" {
				member.Role = "admin"
				m[email] = rosterMember{Member: member, Inherited: true}
			}
		}
	}
	members := []rosterMember{}
	for _, v := range m {
		members = append(members, v)
	}
	sort.Slice(members, func(i, j int) bool { return members[i].Email < members[j].Email })
	writeJSON(w, 200, members)
}

func (g *Gateway) setMember(w http.ResponseWriter, r *http.Request) {
	if !g.requireStepUp(w, r, "roleManagement") {
		return
	}
	var b struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := decodeJSON(w, r, &b); err != nil {
		writeError(w, 400, err)
		return
	}
	err := g.Directory.SetMember(
		r.Context(),
		principal(r),
		r.PathValue("org"),
		r.PathValue("team"),
		b.Email,
		b.Role,
		false,
	)
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}

func (g *Gateway) removeMember(w http.ResponseWriter, r *http.Request) {
	if !g.requireStepUp(w, r, "roleManagement") {
		return
	}
	err := g.Directory.SetMember(
		r.Context(),
		principal(r),
		r.PathValue("org"),
		r.PathValue("team"),
		r.PathValue("email"),
		"",
		true,
	)
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"removed": true})
}

func (g *Gateway) orgAudit(w http.ResponseWriter, r *http.Request) {
	s, _, err := g.Directory.Repo.Read(r.Context())
	if err != nil {
		writeError(w, 503, fmt.Errorf("directory unavailable"))
		return
	}
	org := r.PathValue("org")
	if !access.IsOrgAdmin(access.OrgRole(s, org, principal(r).ID)) {
		accessError(w, access.ErrForbidden)
		return
	}
	events := []access.Event{}
	for _, e := range s.Events {
		if e.OrgID == org {
			events = append(events, e)
		}
	}
	if g.OrganizationEvents != nil {
		extra, err := g.OrganizationEvents(r.Context(), org)
		if err != nil {
			writeError(w, 503, fmt.Errorf("organization audit unavailable"))
			return
		}
		for _, event := range extra {
			if event.OrgID == org {
				events = append(events, event)
			}
		}
		sort.SliceStable(
			events,
			func(i, j int) bool { return events[i].CreatedAt < events[j].CreatedAt },
		)
	}
	writeJSON(w, 200, events)
}

func accessError(w http.ResponseWriter, err error) {
	code := 503
	var validation *access.ValidationError
	if errors.As(err, &validation) {
		code = 400
	}
	if errors.Is(err, access.ErrForbidden) {
		code = 403
	}
	if errors.Is(err, access.ErrNotFound) {
		code = 404
	}
	if code == 503 {
		err = fmt.Errorf("account directory unavailable; retry")
	}
	writeError(w, code, err)
}
