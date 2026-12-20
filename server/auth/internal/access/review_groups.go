package access

import (
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Keep IDs from pre-catalog rosters, including when the last member is removed.
// An explicit archived record always wins over a legacy assignment.
func (t Team) groupCatalog() map[string]ReviewGroup {
	groups := maps.Clone(t.ReviewGroups)
	if groups == nil {
		groups = make(map[string]ReviewGroup)
	}
	for _, member := range t.Reviewers {
		for _, id := range member.Groups() {
			if _, ok := groups[id]; !ok {
				groups[id] = ReviewGroup{ID: id, Name: id}
			}
		}
	}
	return groups
}

func (t Team) ReviewGroupList(includeArchived bool) []ReviewGroup {
	out := []ReviewGroup{}
	for _, group := range t.groupCatalog() {
		if includeArchived || !group.Archived {
			out = append(out, group)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

var (
	groupName     = regexp.MustCompile("^[A-Za-z0-9 -]{1,16}$")
	slugSeparator = regexp.MustCompile("[ -]+")
)

func ChangeReviewGroup(
	s *State,
	u User,
	org, team, id, name string,
	archived *bool,
) (ReviewGroup, error) {
	owner, role := TeamRole(*s, team, u.ID)
	if org != owner || (role != "admin" && role != "editor") {
		return ReviewGroup{}, ErrForbidden
	}
	o := s.Orgs[org]
	t := o.Teams[team]
	t.ReviewGroups = t.groupCatalog()
	group, exists := t.ReviewGroups[id]
	action := "renamed"
	if id != "" && !exists {
		return ReviewGroup{}, ErrNotFound
	}
	if archived != nil {
		if id == "" || name != "" {
			return ReviewGroup{}, invalid("archive or rename one group at a time")
		}
		if group.Archived == *archived {
			return group, nil
		}
		group.Archived = *archived
		action = "archived"
		if !*archived {
			action = "restored"
		}
	} else {
		label := strings.Trim(name, " ")
		if !groupName.MatchString(name) || strings.Trim(label, " -") == "" {
			return ReviewGroup{}, invalid(
				"use 1 to 16 letters, digits, spaces or hyphens, including at least one " +
					"letter or digit",
			)
		}
		for key, other := range t.ReviewGroups {
			if key != id && strings.EqualFold(label, other.Name) {
				return ReviewGroup{}, invalid("this review group name is already in use")
			}
		}
		if id == "" {
			id = strings.Trim(slugSeparator.ReplaceAllString(strings.ToLower(label), "-"), "-")
			if id[0] >= '0' && id[0] <= '9' {
				id = "g-" + id
			}
			if _, used := t.ReviewGroups[id]; used {
				return ReviewGroup{}, invalid("this group ID already exists; choose another name")
			}
			group.ID = id
			action = "created"
			email, err := cleanEmail(u.Email)
			if err == nil && checkReviewDomain(o, email) == nil {
				creator := t.Reviewers[email]
				if creator.Subject != "" && creator.Subject != u.ID {
					return ReviewGroup{}, ErrForbidden
				}
				if creator.Disabled || creator.Group == "" {
					creator = ReviewMember{Email: email, Role: "reviewer", Group: id}
				} else {
					creator.AdditionalGroups = append(slices.Clone(creator.AdditionalGroups), id)
				}
				creator.Subject = u.ID
				if t.Reviewers == nil {
					t.Reviewers = map[string]ReviewMember{}
				}
				t.Reviewers[email] = creator
				audit(s, org, u.ID, "review.group.creator_enrolled", team+"/"+id)
			}
		}
		if group.Name == label {
			return group, nil
		}
		group.Name = label
	}
	t.ReviewGroups[id] = group
	o.Teams[team] = t
	s.Orgs[org] = o
	audit(s, org, u.ID, "review.group."+action, team+"/"+id)
	return group, nil
}
