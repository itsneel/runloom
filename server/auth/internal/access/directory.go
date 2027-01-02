package access

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/auth/internal/consumer"
	"github.com/itsneel/runloom/auth/internal/mcpaccess"
)

var (
	ErrForbidden = errors.New("permission denied")
	ErrNotFound  = errors.New("not found")
)

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }
func invalid(message string) error       { return &ValidationError{Message: message} }

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}
type Member struct {
	Email  string `json:"email"`
	UserID string `json:"user_id"`
	Role   string `json:"role"`
}
type ReviewRouting struct {
	Available bool     `json:"available"`
	Capacity  int      `json:"capacity"`
	Skills    []string `json:"skills,omitempty"`
}

type ReviewMember struct {
	Routing          *ReviewRouting `json:"routing,omitempty"`
	AdditionalGroups []string       `json:"additional_groups,omitempty"`
	Email            string         `json:"email"`
	Subject          string         `json:"subject,omitempty"`
	Role             string         `json:"role"`
	Group            string         `json:"group"`
	Disabled         bool           `json:"disabled,omitempty"`
}

// Groups includes all review assignments, with the primary group first.
func (m ReviewMember) Groups() []string {
	if m.Disabled || m.Group == "" {
		return nil
	}
	return append([]string{m.Group}, m.AdditionalGroups...)
}

type ReviewGroup struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archived bool   `json:"archived"`
}

type Team struct {
	ReviewGroups map[string]ReviewGroup  `json:"review_groups,omitempty"`
	Reviewers    map[string]ReviewMember `json:"reviewers,omitempty"`
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Members      map[string]Member       `json:"members"`
}
type Organization struct {
	Domains   []string          `json:"domains,omitempty"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	ParentID  string            `json:"parent_id,omitempty"`
	CreatedBy string            `json:"created_by,omitempty"`
	Members   map[string]Member `json:"members"`
	Teams     map[string]Team   `json:"teams"`
}
type Event struct {
	TeamID    string `json:"team_id,omitempty"`
	OrgID     string `json:"org_id"`
	Actor     string `json:"actor"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	CreatedAt string `json:"created_at"`
	OldName   string `json:"old_name,omitempty"`
	NewName   string `json:"new_name,omitempty"`
}
type State struct {
	Deletions map[string]OrganizationDeletion `json:"deletions,omitempty"`
	// Keycloak projection only. Disabled descendants also need cleanup.
	native         map[string]nativeOrganization
	nativeChildren map[string][]string

	TeamInvitations map[string]TeamInvitation       `json:"team_invitations,omitempty"`
	MCPEnabled      map[string]bool                 `json:"mcp_enabled,omitempty"`
	MCPConnections  map[string]mcpaccess.Connection `json:"mcp_connections,omitempty"`
	MCPCredentials  map[string]mcpaccess.Credential `json:"mcp_credentials,omitempty"`

	OrganizationBindings map[string]OrganizationBinding `json:"organization_bindings,omitempty"`

	IdentityLease *IdentityLease `json:"identity_lease,omitempty"`

	CreationPolicy string `json:"organization_creation_policy,omitempty"`

	MaxChildOrganizations *int `json:"max_child_organizations,omitempty"`

	ChildOrganizationOverrides map[string]int `json:"child_organization_overrides,omitempty"`

	PlatformRoles   map[string]string           `json:"platform_roles,omitempty"`
	PlatformEvents  []PlatformEvent             `json:"platform_events,omitempty"`
	Secrets         map[string]StoredSecret     `json:"secrets,omitempty"`
	ServiceAccounts map[string]consumer.Account `json:"service_accounts"`
	Users           map[string]User             `json:"users"`
	Orgs            map[string]Organization     `json:"organizations"`
	Events          []Event                     `json:"events"`
}
type TeamView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}
type OrgView struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	ParentID string     `json:"parent_id,omitempty"`
	Role     string     `json:"role"`
	Teams    []TeamView `json:"teams"`
}
type Overview struct {
	User          User      `json:"user"`
	Organizations []OrgView `json:"organizations"`
}
type Directory struct {
	DeleteClient func(context.Context, consumer.Account) error
	Repo         Repository
	// BindRemote is set by service composition roots; identity writes stay in Auth.
	BindRemote func(context.Context, User) (State, error)
}

func NewState() State {
	return State{
		PlatformRoles:   map[string]string{},
		Users:           map[string]User{},
		Orgs:            map[string]Organization{},
		Events:          []Event{},
		ServiceAccounts: map[string]consumer.Account{},
	}
}

func (d *Directory) Update(ctx context.Context, fn func(*State) error) error {
	return d.UpdateModule(ctx, "identity", fn)
}

func (d *Directory) UpdateModule(ctx context.Context, scope string, fn func(*State) error) error {
	repo := d.Repo.Module(scope)
	for attempt := 0; attempt < 32; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Read only the owning module's update state. Authorization receives a
		// tenancy projection; it is never written into another module's records.
		s, revision, err := repo.ReadOwned(ctx)
		if err != nil {
			return err
		}
		if scope != "identity" {
			identity, _, err := d.Repo.Module("identity").ReadOwned(ctx)
			if err != nil {
				return err
			}
			s.Orgs = identity.Orgs
			s.Users = identity.Users
		}
		before, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if err = fn(&s); err != nil {
			return err
		}
		switch scope {
		case "identity":
			var previous State
			if err := json.Unmarshal(before, &previous); err != nil {
				return err
			}
			if err := validateOrganizationMembershipChanges(previous, s); err != nil {
				return err
			}
			s.Secrets = nil
			s.ServiceAccounts = nil
		case "secrets":
			s.Users = nil
			s.Orgs = nil
			s.ServiceAccounts = nil
		case "mcp", "consumers":
			s.Users = nil
			s.Orgs = nil
			s.Secrets = nil
		}
		after, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if bytes.Equal(before, after) {
			return nil
		}
		ok, err := repo.Swap(ctx, revision, s)
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
	}
	return fmt.Errorf("membership changed concurrently; retry")
}

func memberRole(members map[string]Member, user string) string {
	for _, m := range members {
		if m.UserID == user && user != "" {
			return m.Role
		}
	}
	return ""
}
func OrgRole(s State, org, user string) string { return memberRole(s.Orgs[org].Members, user) }
func IsOrgAdmin(role string) bool              { return role == "owner" || role == "admin" }

// TeamOrganization returns the unique owner of a team storage key.
// Inconsistent directory records cannot authorize resource access.
func TeamOrganization(s State, team string) string {
	if team == "" {
		return ""
	}
	owner := ""
	for id, org := range s.Orgs {
		entry, ok := org.Teams[team]
		if !ok {
			continue
		}
		if owner != "" || id == "" || (org.ID != "" && org.ID != id) ||
			(entry.ID != "" && entry.ID != team) {
			return ""
		}
		owner = id
	}
	return owner
}

// TeamRole resolves a current member only within the unique owning organization.
func TeamRole(s State, team, user string) (string, string) {
	id := TeamOrganization(s, team)
	if id == "" || user == "" {
		return id, ""
	}
	role := OrgRole(s, id, user)
	if IsOrgAdmin(role) {
		return id, "admin"
	}
	if role == "member" {
		switch role := memberRole(s.Orgs[id].Teams[team].Members, user); role {
		case "admin", "editor", "viewer":
			return id, role
		}
	}
	return id, ""
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 {
		return "", invalid("name must contain 1 to 120 characters")
	}
	return name, nil
}

func cleanEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return "", invalid("valid email required")
	}
	return email, nil
}

func audit(s *State, org, user, action, target string) {
	s.Events = append(
		s.Events,
		Event{
			OrgID:     org,
			Actor:     user,
			Action:    action,
			Target:    target,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		},
	)
}

func (d *Directory) Bind(ctx context.Context, u User) (State, error) {
	if d.BindRemote != nil {
		return d.BindRemote(ctx, u)
	}
	email, err := cleanEmail(u.Email)
	if err != nil {
		return State{}, err
	}
	u.Email = email
	s, _, err := d.Repo.Read(ctx)
	if err != nil {
		return s, err
	}
	if reviewOnly(s, u) {
		return s, ErrForbidden
	}
	dirty := s.Users[u.ID] != u
	for _, o := range s.Orgs {
		m, ok := o.Members[u.Email]
		if ok && m.UserID == "" && memberRole(o.Members, u.ID) == "" {
			dirty = true
		}
	}
	if !dirty {
		return s, nil
	}
	err = d.Update(ctx, func(s *State) error {
		if reviewOnly(*s, u) {
			return ErrForbidden
		}
		s.Users[u.ID] = u
		for id, o := range s.Orgs {
			if m, ok := o.Members[u.Email]; ok && m.UserID == "" {
				// Do not bind a second membership to an already enrolled subject.
				if memberRole(o.Members, u.ID) != "" {
					continue
				}
				m.UserID = u.ID
				o.Members[u.Email] = m
				for tid, t := range o.Teams {
					if tm, ok := t.Members[u.Email]; ok && tm.UserID == "" {
						tm.UserID = u.ID
						t.Members[u.Email] = tm
						o.Teams[tid] = t
					}
				}
				s.Orgs[id] = o
				audit(s, id, u.ID, "membership.accepted", u.Email)
			}
		}
		return nil
	})
	if err != nil {
		return s, err
	}
	s, _, err = d.Repo.Read(ctx)
	return s, err
}

func View(s State, u User) Overview {
	out := Overview{User: u, Organizations: []OrgView{}}
	for id, o := range s.Orgs {
		role := OrgRole(s, id, u.ID)
		if role == "" {
			continue
		}
		v := OrgView{ID: id, Name: o.Name, ParentID: o.ParentID, Role: role, Teams: []TeamView{}}
		for tid, t := range o.Teams {
			_, tr := TeamRole(s, tid, u.ID)
			if tr != "" {
				v.Teams = append(v.Teams, TeamView{ID: tid, Name: t.Name, Role: tr})
			}
		}
		sort.Slice(v.Teams, func(i, j int) bool { return v.Teams[i].Name < v.Teams[j].Name })
		out.Organizations = append(out.Organizations, v)
	}
	sort.Slice(
		out.Organizations,
		func(i, j int) bool { return out.Organizations[i].Name < out.Organizations[j].Name },
	)
	return out
}

func (d *Directory) CreateOrg(ctx context.Context, u User, name string) (string, error) {
	return d.CreateOrganization(ctx, u, name, "")
}

func (d *Directory) CreateOrganization(
	ctx context.Context,
	u User,
	name, parent string,
) (string, error) {
	return d.CreateStudioOrganization(ctx, u, name, parent, false)
}

// CreateStudioOrganization checks the current creation policy and the caller's
// platform session before applying the administrator exception for roots.
func (d *Directory) CreateStudioOrganization(
	ctx context.Context,
	u User,
	name, parent string,
	platformSession bool,
) (string, error) {
	name, err := cleanName(name)
	if err != nil {
		return "", err
	}
	id := uuid.NewString()
	err = d.Update(ctx, func(s *State) error {
		policy := OrganizationCreationPolicy(*s)
		if u.ID == "" || policy == CreationLocked {
			return ErrForbidden
		}
		if parent == "" {
			if policy != CreationOpen &&
				(!platformSession || s.PlatformRoles[u.ID] != PlatformAdmin) {
				return ErrForbidden
			}
			if !availableForRoot(*s, u) {
				return invalid("a user can belong to only one organization family")
			}
		} else {
			p, ok := s.Orgs[parent]
			if !ok || !IsOrgAdmin(OrgRole(*s, parent, u.ID)) {
				return ErrForbidden
			}
			if p.ParentID != "" {
				return invalid("child organizations cannot contain another child organization")
			}
			if !HasChildCapacity(*s, parent) {
				return invalid(
					fmt.Sprintf("this parent has reached its limit of %d child organizations",
						OrganizationChildLimit(*s, parent)),
				)
			}
		}
		addOrganization(
			s,
			id,
			u.ID,
			name,
			parent,
			Member{Email: u.Email, UserID: u.ID, Role: "owner"},
		)
		return nil
	})
	return id, err
}

func (d *Directory) CreateTeam(ctx context.Context, u User, org, name string) (string, error) {
	name, err := cleanName(name)
	if err != nil {
		return "", err
	}
	id := uuid.NewString()
	err = d.Update(ctx, func(s *State) error {
		if !IsOrgAdmin(OrgRole(*s, org, u.ID)) {
			return ErrForbidden
		}
		o := s.Orgs[org]
		o.Teams[id] = Team{ID: id, Name: name, Members: map[string]Member{}}
		s.Orgs[org] = o
		audit(s, org, u.ID, "team.created", id)
		return nil
	})
	return id, err
}

func (d *Directory) RenameTeam(ctx context.Context, actor User, orgID, teamID, name string) error {
	return d.Update(ctx, func(s *State) error {
		ownerOrg, role := TeamRole(*s, teamID, actor.ID)
		if ownerOrg != orgID || role != "admin" {
			return ErrForbidden
		}
		name, err := cleanName(name)
		if err != nil {
			return err
		}
		teams := s.Orgs[orgID].Teams
		team := teams[teamID]
		if team.Name == name {
			return nil
		}
		previous := team.Name
		team.Name = name
		teams[teamID] = team
		audit(s, orgID, actor.ID, "team.renamed", teamID)
		event := &s.Events[len(s.Events)-1]
		event.OldName, event.NewName = previous, name
		return nil
	})
}

func (d *Directory) SetMember(
	ctx context.Context,
	u User,
	org, team, email, role string,
	remove bool,
) error {
	email, err := cleanEmail(email)
	if err != nil {
		return err
	}
	return d.Update(ctx, func(s *State) error {
		ownRole := OrgRole(*s, org, u.ID)
		o, ok := s.Orgs[org]
		if !ok {
			return ErrNotFound
		}
		if team == "" {
			if !IsOrgAdmin(ownRole) {
				return ErrForbidden
			}
			previous := o.Members[email]
			if !remove && role != "owner" && role != "admin" && role != "member" {
				return invalid("invalid organization role")
			}
			if (previous.Role == "owner" || role == "owner") && ownRole != "owner" {
				return ErrForbidden
			}
			if previous.Role == "owner" && previous.UserID != "" && (remove || role != "owner") {
				owners := 0
				for _, m := range o.Members {
					if m.Role == "owner" && m.UserID != "" {
						owners++
					}
				}
				if owners <= 1 {
					return invalid("organization must retain a verified owner")
				}
			}
			if remove {
				delete(o.Members, email)
				for id, t := range o.Teams {
					delete(t.Members, email)
					o.Teams[id] = t
				}
			} else {
				m := previous
				m.Email = email
				m.Role = role
				// New invitations bind only on a request carrying the verified email.
				// Cached profiles may refer to an old or recycled email address.
				o.Members[email] = m
			}
		} else {
			if err := requireTeamAdmin(*s, org, team, u.ID); err != nil {
				return err
			}
			if !remove {
				_, err := assignTeamMember(s, u.ID, org, team, email, role, false)
				return err
			}
			delete(o.Teams[team].Members, email)
		}
		if remove {
			for key, invite := range s.TeamInvitations {
				if invite.Org == org && invite.Email == email &&
					(team == "" || invite.Team == team) {
					delete(s.TeamInvitations, key)
				}
			}
		}
		s.Orgs[org] = o
		action := "membership.updated"
		if remove {
			action = "membership.removed"
		}
		audit(s, org, u.ID, action, team+":"+email+":"+role)
		return nil
	})
}
