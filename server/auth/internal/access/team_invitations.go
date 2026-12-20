package access

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
)

// Pending notifications are committed with the access grant and survive restarts.
type TeamInvitation struct {
	ID          string
	Org         string
	Team        string
	Email       string
	OrgName     string
	TeamName    string
	NextAttempt time.Time
	Attempts    int
}

func requireTeamAdmin(s State, org, team, actor string) error {
	actual, role := TeamRole(s, team, actor)
	if actual != org || role != "admin" {
		return ErrForbidden
	}
	return nil
}

func TeamCandidates(s State, org, team, actor string) ([]string, error) {
	if err := requireTeamAdmin(s, org, team, actor); err != nil {
		return nil, err
	}
	o := s.Orgs[org]
	result := []string{}
	for email, m := range o.Members {
		if _, assigned := o.Teams[team].Members[email]; !assigned && !IsOrgAdmin(m.Role) {
			result = append(result, email)
		}
	}
	sort.Strings(result)
	return result, nil
}

func assignTeamMember(s *State, actor, org, team, email, role string, addOnly bool) (bool, error) {
	if role != "admin" && role != "editor" && role != "viewer" {
		return false, invalid("invalid team role")
	}
	o := s.Orgs[org]
	m, ok := o.Members[email]
	if !ok {
		return false, invalid("add this person to the organization first")
	}
	t := o.Teams[team]
	prior, assigned := t.Members[email]
	if (assigned && (addOnly || prior.Role == role)) || (addOnly && IsOrgAdmin(m.Role)) {
		return false, nil
	}
	newAccess := !assigned && !IsOrgAdmin(m.Role)
	m.Role = role
	if t.Members == nil {
		t.Members = map[string]Member{}
	}
	t.Members[email] = m
	o.Teams[team] = t
	if newAccess {
		invite := TeamInvitation{
			ID:       uuid.NewString(),
			Org:      org,
			Team:     team,
			Email:    email,
			OrgName:  o.Name,
			TeamName: t.Name,
		}
		if s.TeamInvitations == nil {
			s.TeamInvitations = map[string]TeamInvitation{}
		}
		s.TeamInvitations[invite.ID] = invite
	}
	audit(s, org, actor, "membership.updated", team+":"+email+":"+role)
	return newAccess, nil
}

func (d *Directory) AddTeamMembers(
	ctx context.Context,
	u User,
	org, team string,
	emails []string,
	role string,
) (int, error) {
	if len(emails) == 0 || len(emails) > 100 {
		return 0, invalid("select 1 to 100 members")
	}
	var added int
	err := d.Update(ctx, func(s *State) error {
		if err := requireTeamAdmin(*s, org, team, u.ID); err != nil {
			return err
		}
		added = 0
		for _, raw := range emails {
			email, err := cleanEmail(raw)
			if err != nil {
				return err
			}
			fresh, err := assignTeamMember(s, u.ID, org, team, email, role, true)
			if err != nil {
				return err
			}
			if fresh {
				added++
			}
		}
		return nil
	})
	return added, err
}
