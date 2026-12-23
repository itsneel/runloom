package access

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Organization creation policies control independent roots and child organizations.
const (
	CreationOpen       = "open"
	CreationRestricted = "restricted"
	CreationLocked     = "locked"
)

// OrganizationCreationPolicy defaults to restricted on new and upgraded installations.
// Treat an unrecognized stored policy as locked until an administrator repairs it.
func OrganizationCreationPolicy(s State) string {
	switch s.CreationPolicy {
	case "", CreationRestricted:
		return CreationRestricted
	case CreationOpen:
		return CreationOpen
	default:
		return CreationLocked
	}
}

// HasChildCapacity reports whether another child fits under the effective limit.
func HasChildCapacity(s State, parent string) bool {
	remaining := OrganizationChildLimit(s, parent)
	for _, child := range s.Orgs {
		if child.ParentID == parent {
			remaining--
		}
	}
	return remaining > 0
}

func addOrganization(s *State, id, actor, name, parent string, owner Member) {
	teamID := uuid.NewString()
	s.Orgs[id] = Organization{
		ID:        id,
		Name:      name,
		ParentID:  parent,
		CreatedBy: actor,
		Members:   map[string]Member{owner.Email: owner},
		Teams: map[string]Team{
			teamID: {ID: teamID, Name: "General", Members: map[string]Member{}},
		},
	}
	audit(s, id, actor, "organization.created", id)
}

// ProvisionOrganization lets a platform administrator create a root for an existing user.
func (d *Directory) ProvisionOrganization(
	ctx context.Context, actor User, name, ownerEmail string,
) (string, error) {
	name, err := cleanName(name)
	if err != nil {
		return "", err
	}
	email, err := cleanEmail(ownerEmail)
	if err != nil {
		return "", err
	}
	id := uuid.NewString()
	err = d.Update(ctx, func(s *State) error {
		if s.PlatformRoles[actor.ID] != PlatformAdmin ||
			OrganizationCreationPolicy(*s) == CreationLocked {
			return ErrForbidden
		}
		var owner User
		for _, user := range s.Users {
			if user.Email == email {
				if owner.ID != "" {
					return invalid("multiple identities match this email")
				}
				owner = user
			}
		}
		if owner.ID == "" || reviewOnly(*s, owner) {
			return invalid("the owner must first sign in to Studio with a verified email")
		}
		if !availableForRoot(*s, owner) {
			return invalid("the owner already has an organization membership or pending invitation")
		}
		// A cached email is not proof of ownership. Another recipient must bind
		// this pending grant with a verified email on their own Studio request.
		member := Member{Email: email, Role: "owner"}
		if owner.ID == actor.ID {
			member.UserID = actor.ID
		}
		addOrganization(s, id, actor.ID, name, "", member)
		s.PlatformEvents = append(s.PlatformEvents, PlatformEvent{
			Actor: actor.ID, Target: id, Action: "organization.provisioned",
			Reason:    "Provisioned an independent organization",
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		})
		return nil
	})
	return id, err
}
