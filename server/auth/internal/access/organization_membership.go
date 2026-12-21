package access

import (
	"fmt"
	"strings"

	"github.com/itsneel/runloom/auth/internal/config"
)

func organizationFamily(o Organization) string {
	if o.ParentID != "" {
		return o.ParentID
	}
	return o.ID
}

func samePerson(a, b Member) bool {
	return a.UserID != "" && a.UserID == b.UserID ||
		a.Email != "" && strings.EqualFold(a.Email, b.Email)
}

// Validate new grants (including pending invitations and invitation acceptance).
// Existing grants can still be removed to repair old or operator-created data.
func validateOrganizationMembershipChanges(previous, next State) error {
	for id, org := range next.Orgs {
		old := previous.Orgs[id]
		// Check only additions so an operator can lower the limit without locking out
		// existing teams. Directory.Update repeats this check after a revision conflict.
		if len(org.Teams) > len(old.Teams) {
			limit, err := config.TeamLimit("RUNLOOM_MAX_TEAMS_PER_ORGANIZATION")
			if err != nil {
				return err
			}
			if len(org.Teams) > limit {
				return invalid(fmt.Sprintf("organization team limit reached (maximum %d)", limit))
			}
		}
		for email, member := range org.Members {
			prior, exists := old.Members[email]
			if exists && prior.UserID == member.UserID && prior.Email == member.Email &&
				old.ParentID == org.ParentID {
				continue
			}
			for otherID, other := range next.Orgs {
				if otherID == id || organizationFamily(other) == organizationFamily(org) {
					continue
				}
				for _, candidate := range other.Members {
					if samePerson(member, candidate) {
						return invalid(
							"a user can belong to only one organization family; remove " +
								"memberships and pending invitations in the other family first",
						)
					}
				}
			}
		}
	}
	return nil
}

func CanCreateRootOrganization(s State, user User) bool {
	policy := OrganizationCreationPolicy(s)
	return (policy == CreationOpen || policy == CreationRestricted &&
		s.PlatformRoles[user.ID] == PlatformAdmin) && availableForRoot(s, user)
}

// Memberships and pending invitations both reserve an organization family.
func availableForRoot(s State, user User) bool {
	if user.ID == "" {
		return false
	}
	for _, org := range s.Orgs {
		for _, member := range org.Members {
			if samePerson(member, Member{UserID: user.ID, Email: user.Email}) {
				return false
			}
		}
	}
	return true
}
