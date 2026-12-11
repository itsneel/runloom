package access

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
)

var reviewGroup = regexp.MustCompile("^[a-z][a-z0-9-]{0,63}$")

// Enrolling in review does not enroll a subject in Studio's first-org onboarding.
func reviewOnly(s State, u User) bool {
	reviewer := false
	for _, o := range s.Orgs {
		if m, ok := o.Members[u.Email]; ok && (m.UserID == "" || m.UserID == u.ID) {
			return false
		}
		if memberRole(o.Members, u.ID) != "" {
			return false
		}
		for _, t := range o.Teams {
			for _, m := range t.Reviewers {
				if m.Subject == u.ID || m.Subject == "" && m.Email == u.Email {
					reviewer = true
				}
			}
		}
	}
	return reviewer && s.PlatformRoles[u.ID] == ""
}

type ReviewTeam struct {
	Groups []string `json:"groups,omitempty"`
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Role   string   `json:"role"`
	Group  string   `json:"group,omitempty"`
	Manage bool     `json:"manage"`
	Admin  bool     `json:"admin"`
}

func ReviewTeams(s State, u User) []ReviewTeam {
	teams := []ReviewTeam{}
	for _, o := range s.Orgs {
		for _, t := range o.Teams {
			_, role := TeamRole(s, t.ID, u.ID)
			admin := role == "admin"
			m := t.Reviewers[strings.ToLower(u.Email)]
			if m.Subject != u.ID || m.Disabled {
				m = ReviewMember{}
			}
			if admin || m.Role != "" {
				teams = append(teams, ReviewTeam{ID: t.ID, Name: t.Name, Role: m.Role, Group: m.Group, Groups: m.Groups(), Manage: admin || m.Role == "review_manager", Admin: admin})
			}
		}
	}
	sort.Slice(teams, func(i, j int) bool { return teams[i].ID < teams[j].ID })
	return teams
}

func (d *Directory) BindReview(ctx context.Context, u User) error {
	email, err := cleanEmail(u.Email)
	if err != nil || u.ID == "" {
		return ErrForbidden
	}
	return d.Update(ctx, func(s *State) error {
		for org, o := range s.Orgs {
			for tid, t := range o.Teams {
				if m, ok := t.Reviewers[email]; ok && !m.Disabled && m.Subject == "" {
					m.Subject = u.ID
					t.Reviewers[email] = m
					o.Teams[tid] = t
					s.Orgs[org] = o
				}
			}
		}
		return nil
	})
}

func NewReviewMember(email, role, group string) (ReviewMember, error) {
	email, err := cleanEmail(email)
	role, group = strings.TrimSpace(role), strings.TrimSpace(group)
	if err != nil || !reviewGroup.MatchString(group) || (role != "reviewer" && role != "review_manager") {
		return ReviewMember{}, invalid("enter a valid email, role and review group")
	}
	return ReviewMember{Email: email, Role: role, Group: group}, nil
}

func ParseReviewCSV(raw string) ([]ReviewMember, error) {
	if len(raw) > 256*1024 {
		return nil, invalid("CSV exceeds 256 KiB")
	}
	r := csv.NewReader(strings.NewReader(raw))
	r.TrimLeadingSpace = true
	header, e := r.Read()
	if e != nil || strings.Join(header, ",") != "email,role,group" {
		return nil, invalid("expected CSV header email,role,group")
	}
	seen := map[string]ReviewMember{}
	rows := []ReviewMember{}
	for {
		row, e := r.Read()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil || len(row) != 3 {
			return nil, invalid("invalid CSV row")
		}
		m, e := NewReviewMember(row[0], row[1], row[2])
		if e != nil {
			return nil, e
		}
		email := m.Email
		if prev, ok := seen[email]; ok {
			if prev.Role != m.Role || prev.Group != m.Group {
				return nil, invalid("conflicting rows for an email")
			}
			continue
		}
		seen[email] = m
		rows = append(rows, m)
		if len(rows) > 1000 {
			return nil, invalid("import up to 1000 members")
		}
	}
	if len(rows) == 0 {
		return nil, invalid("CSV contains no members")
	}
	return rows, nil
}

type ReviewChange struct {
	Email  string `json:"email"`
	Action string `json:"action"`
}

func checkReviewDomain(org Organization, email string) error {
	if len(org.Domains) == 0 {
		return nil
	}
	domain := email[strings.LastIndexByte(email, '@')+1:]
	for _, allowed := range org.Domains {
		if strings.EqualFold(domain, allowed) {
			return nil
		}
	}
	return invalid("email domain " + domain + " is outside this organization’s allowed domains")
}

func ManageReview(s *State, u User, team, op string, rows []ReviewMember) ([]ReviewMember, []ReviewChange, error) {
	org, studioRole := TeamRole(*s, team, u.ID)
	o, ok := s.Orgs[org]
	if !ok {
		return nil, nil, ErrForbidden
	}
	t := o.Teams[team]
	manager := t.Reviewers[strings.ToLower(u.Email)]
	admin := studioRole == "admin"
	if !admin && (manager.Subject != u.ID || manager.Disabled || manager.Role != "review_manager") {
		return nil, nil, ErrForbidden
	}
	members := []ReviewMember{}
	changes := []ReviewChange{}
	if op == "list" {
		for _, m := range t.Reviewers {
			if !m.Disabled {
				m.Subject = ""
				members = append(members, m)
			}
		}
		sort.Slice(members, func(i, j int) bool { return members[i].Email < members[j].Email })
		return members, changes, nil
	}
	if op == "add" || op == "preview" || op == "import" {
		for _, member := range rows {
			if err := checkReviewDomain(o, member.Email); err != nil {
				return nil, nil, err
			}
		}
	}
	if t.Reviewers == nil {
		t.Reviewers = map[string]ReviewMember{}
	}
	known := map[string]bool{}
	for _, member := range t.Reviewers {
		for _, group := range member.Groups() {
			known[group] = true
		}
	}
	var created []string
	for _, m := range rows {
		if op != "remove" && !known[m.Group] {
			known[m.Group] = true
			created = append(created, m.Group)
		}
		old, ok := t.Reviewers[m.Email]
		if !admin && (m.Role == "review_manager" || old.Role == "review_manager") {
			return nil, nil, ErrForbidden
		}
		if op == "add" && ok && !old.Disabled && (m.Role != old.Role || m.Group != old.Group) {
			return nil, nil, invalid("this member already belongs to this review team; use import to change their role or group")
		}
		action := "added"
		if ok {
			action = "updated"
			m.Subject = old.Subject
			if !old.Disabled && m.Group == old.Group {
				m.AdditionalGroups = old.AdditionalGroups
			}
		}
		if op == "remove" {
			if !ok || old.Disabled {
				return nil, nil, ErrNotFound
			}
			m = old
			m.Disabled = true
			action = "removed"
		}
		if ok && m.Disabled == old.Disabled && m.Role == old.Role && m.Group == old.Group && slices.Equal(m.AdditionalGroups, old.AdditionalGroups) {
			action = "unchanged"
		}
		changes = append(changes, ReviewChange{m.Email, action})
		if op != "preview" && action != "unchanged" {
			t.Reviewers[m.Email] = m
			audit(s, org, u.ID, "review.member."+action, team+"/"+m.Email)
		}
	}
	// A group first exists when its first roster row is applied.
	email, err := cleanEmail(u.Email)
	if len(created) > 0 && op != "preview" && err == nil && checkReviewDomain(o, email) == nil {
		creator := t.Reviewers[email]
		if creator.Subject != "" && creator.Subject != u.ID {
			return nil, nil, ErrForbidden
		}
		for _, group := range created {
			if slices.Contains(creator.Groups(), group) {
				continue
			}
			if creator.Disabled || creator.Group == "" {
				creator = ReviewMember{Email: email, Subject: u.ID, Role: "reviewer", Group: group}
			} else {
				creator.AdditionalGroups = append(creator.AdditionalGroups, group)
			}
			creator.Subject = u.ID
			t.Reviewers[email] = creator
			audit(s, org, u.ID, "review.group.creator_enrolled", team+"/"+group)
		}
	}
	o.Teams[team] = t
	s.Orgs[org] = o
	return members, changes, nil
}
