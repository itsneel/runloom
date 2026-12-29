package access

import (
	"context"
	"errors"

	"github.com/itsneel/runloom/management/internal/consumer"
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
type Team struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Members map[string]Member `json:"members"`
}
type Organization struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Members map[string]Member `json:"members"`
	Teams   map[string]Team   `json:"teams"`
}
type Event struct {
	OrgID     string `json:"org_id"`
	Actor     string `json:"actor"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	CreatedAt string `json:"created_at"`
}
type State struct {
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
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Role  string     `json:"role"`
	Teams []TeamView `json:"teams"`
}
type Overview struct {
	User          User      `json:"user"`
	Organizations []OrgView `json:"organizations"`
}
type Directory struct {
	Repo Repository
	// BindRemote is set by service composition roots; identity writes stay in Auth.
	BindRemote func(context.Context, User) (State, error)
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

func IsOrgAdmin(role string) bool { return role == "owner" || role == "admin" }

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

func (d *Directory) Bind(ctx context.Context, u User) (State, error) {
	if d.BindRemote == nil {
		return State{}, ErrForbidden
	}
	return d.BindRemote(ctx, u)
}
