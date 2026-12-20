package access

import (
	"context"
	"strings"
	"time"
)

const (
	PlatformAdmin = "platform_admin"
	PlatformStaff = "platform_staff"
)

type PlatformEvent struct {
	Actor        string `json:"actor"`
	Target       string `json:"target"`
	Action       string `json:"action"`
	PreviousRole string `json:"previous_role"`
	Role         string `json:"role"`
	Reason       string `json:"reason"`
	CreatedAt    string `json:"created_at"`
}

// Platform permissions never participate in OrgRole or TeamRole.
func PlatformPermissions(role string) []string {
	p := []string{}
	if role == PlatformAdmin || role == PlatformStaff {
		p = append(p, "platform.organizations.read", "platform.health.read")
	}
	if role == PlatformAdmin {
		p = append(
			p,
			"platform.staff.manage",
			"platform.audit.read",
			"platform.organizations.configure",
			"platform.storage.manage",
			"platform.system-workflows.read",
		)
	}
	return p
}

func HasPlatformPermission(s State, user, permission string) bool {
	for _, p := range PlatformPermissions(s.PlatformRoles[user]) {
		if p == permission {
			return true
		}
	}
	return false
}

func platformAdmins(s *State) int {
	n := 0
	for _, role := range s.PlatformRoles {
		if role == PlatformAdmin {
			n++
		}
	}
	return n
}

// SetPlatformRole rechecks the actor and last-admin invariant within the same
// compare-and-swap transaction as the grant/revocation and its audit event.
func (d *Directory) SetPlatformRole(
	ctx context.Context,
	actor User,
	email, role, reason string,
) error {
	if role != "" && role != PlatformAdmin && role != PlatformStaff {
		return invalid("invalid platform role")
	}
	reason = strings.TrimSpace(reason)
	if len(reason) < 3 || len(reason) > 300 {
		return invalid("provide a reason between 3 and 300 characters")
	}
	email, err := cleanEmail(email)
	if err != nil {
		return err
	}
	return d.Update(ctx, func(s *State) error {
		if !HasPlatformPermission(*s, actor.ID, "platform.staff.manage") {
			return ErrForbidden
		}
		var target string
		for id, u := range s.Users {
			if u.Email == email {
				if target != "" {
					return invalid(
						"multiple user identities match this email; resolve the identity " +
							"conflict before assigning platform access",
					)
				}
				target = id
			}
		}
		if target == "" {
			return invalid(
				"user must sign in with a verified email before platform access can be assigned",
			)
		}
		previous := s.PlatformRoles[target]
		if previous == role {
			return nil
		}
		if previous == PlatformAdmin && role != PlatformAdmin && platformAdmins(s) <= 1 {
			return invalid("cannot remove the last platform administrator")
		}
		if s.PlatformRoles == nil {
			s.PlatformRoles = map[string]string{}
		}
		if role == "" {
			delete(s.PlatformRoles, target)
		} else {
			s.PlatformRoles[target] = role
		}
		s.PlatformEvents = append(
			s.PlatformEvents,
			PlatformEvent{
				Actor:        actor.ID,
				Target:       target,
				Action:       "platform.role.changed",
				PreviousRole: previous,
				Role:         role,
				Reason:       reason,
				CreatedAt:    time.Now().UTC().Format(time.RFC3339Nano),
			},
		)
		return nil
	})
}

// KeycloakBootstrapOpen also checks history so a missing assignment cannot
// reopen automatic enrollment after an administrator has been provisioned.
func (s State) KeycloakBootstrapOpen() bool {
	if platformAdmins(&s) != 0 {
		return false
	}
	for _, event := range s.PlatformEvents {
		if event.Role == PlatformAdmin || event.PreviousRole == PlatformAdmin ||
			event.Action == "platform.admin.bootstrapped" {
			return false
		}
	}
	return true
}

// BootstrapPlatformAdmin is the explicit operator-only CLI path.
func (d *Directory) BootstrapPlatformAdmin(ctx context.Context, user User) error {
	return d.Update(ctx, func(s *State) error {
		if s.Users[user.ID].ID == "" {
			return invalid("bootstrap user must already exist")
		}
		if platformAdmins(s) > 0 {
			return nil
		}
		s.grantFirstPlatformAdmin(
			user,
			"operator:bootstrap",
			"Explicit first platform administrator setup",
		)
		return nil
	})
}

// BootstrapMappedPlatformAdmin runs after platform authentication and a direct
// Keycloak mapping check. Recheck eligibility on every compare-and-swap retry.
func (d *Directory) BootstrapMappedPlatformAdmin(ctx context.Context, user User) error {
	return d.Update(ctx, func(s *State) error {
		if !s.KeycloakBootstrapOpen() {
			return nil
		}
		if user.ID == "" || s.Users[user.ID].ID != user.ID || reviewOnly(*s, user) {
			return ErrForbidden
		}
		s.grantFirstPlatformAdmin(
			user,
			user.ID,
			"Direct Keycloak client role "+platformBootstrapRole,
		)
		return nil
	})
}

func (s *State) grantFirstPlatformAdmin(user User, actor, reason string) {
	if s.PlatformRoles == nil {
		s.PlatformRoles = map[string]string{}
	}
	s.PlatformEvents = append(s.PlatformEvents, PlatformEvent{
		Actor: actor, Target: user.ID, Action: "platform.admin.bootstrapped",
		PreviousRole: s.PlatformRoles[user.ID], Role: PlatformAdmin, Reason: reason,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
	s.PlatformRoles[user.ID] = PlatformAdmin
}
