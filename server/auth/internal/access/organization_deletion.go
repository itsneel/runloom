package access

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

// OrganizationDeletion remains in identity storage until every owner has finished.
// Keep IDs even if a previous attempt already erased the corresponding records.
type OrganizationDeletion struct {
	ID            string               `json:"id"`
	Name          string               `json:"name"`
	Organizations []OrganizationTarget `json:"organizations"`
	Ready         bool                 `json:"ready"`
}

// OrganizationTarget pins a single organization and its resources for retries.
type OrganizationTarget struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ParentID   string   `json:"parent_id,omitempty"`
	ProviderID string   `json:"provider_id,omitempty"`
	TeamIDs    []string `json:"team_ids"`
	AccountIDs []string `json:"account_ids"`
}

func (s State) deleting(id string) bool {
	providerID := s.native[id].ID
	for _, job := range s.Deletions {
		for _, o := range job.Organizations {
			if o.ID == id || providerID != "" && o.ProviderID == providerID {
				return true
			}
		}
	}
	return false
}

func (job OrganizationDeletion) includes(org, team string) bool {
	for _, o := range job.Organizations {
		if o.ID == org || team != "" && slices.Contains(o.TeamIDs, team) {
			return true
		}
	}
	return false
}

func (job OrganizationDeletion) clearEvents(s *State) {
	s.Events = slices.DeleteFunc(s.Events, func(event Event) bool {
		return job.includes(event.OrgID, event.TeamID)
	})
}

// CanDeleteOrganization reports the descendant count, including disabled
// children, and whether the entire subtree belongs to Runloom. The caller
// still checks the feature setting, platform administrator role and MFA.
func (s State) CanDeleteOrganization(id string) (int, bool) {
	ids, ok := s.deletionTree(id)
	if !ok {
		return 0, false
	}
	return len(ids) - 1, true
}

func (s State) deletionTree(id string) ([]string, bool) {
	if _, exists := s.Orgs[id]; !exists || id == "" {
		return nil, false
	}
	children := s.nativeChildren
	if s.native == nil {
		children = make(map[string][]string)
		for key, o := range s.Orgs {
			if o.ParentID != "" {
				children[o.ParentID] = append(children[o.ParentID], key)
			}
		}
		for _, keys := range children {
			slices.Sort(keys)
		}
	}
	// Parents precede their children. Provider removal runs in reverse.
	ids := []string{id}
	seen := map[string]bool{}
	for i := 0; i < len(ids); i++ {
		key := ids[i]
		if seen[key] || s.deleting(key) ||
			(s.native != nil && !s.native[key].managedByRunloom(key)) {
			return nil, false
		}
		seen[key] = true
		ids = append(ids, children[key]...)
	}
	for _, pending := range s.Deletions {
		for _, target := range pending.Organizations {
			if seen[target.ParentID] {
				return nil, false
			}
		}
	}
	return ids, true
}

func (s *State) freezeOrganization(actor, id, reason string) (OrganizationDeletion, error) {
	if actor == "" || s.PlatformRoles[actor] != PlatformAdmin {
		return OrganizationDeletion{}, ErrForbidden
	}
	if prior, ok := s.Deletions[id]; ok {
		return prior, nil
	}
	root, ok := s.Orgs[id]
	if id == "" || !ok {
		return OrganizationDeletion{}, ErrNotFound
	}
	ids, eligible := s.deletionTree(id)
	if !eligible {
		return OrganizationDeletion{}, ErrForbidden
	}
	job := OrganizationDeletion{ID: id, Name: root.Name}
	for _, key := range ids {
		org, active := s.Orgs[key]
		native := s.native[key]
		if !active {
			org.Name = native.Name
			org.ParentID = attribute(native, "runloom.parent_id")
			org.Teams = s.OrganizationBindings[key].Teams
		}
		job.Organizations = append(job.Organizations, OrganizationTarget{
			ID: key, Name: org.Name, ParentID: org.ParentID, ProviderID: native.ID,
			TeamIDs: slices.Sorted(maps.Keys(org.Teams)),
		})
		delete(s.Orgs, key)
		delete(s.OrganizationBindings, key)
		delete(s.ChildOrganizationOverrides, key)
	}
	maps.DeleteFunc(s.TeamInvitations, func(_ string, invite TeamInvitation) bool {
		return job.includes(invite.Org, invite.Team)
	})
	job.clearEvents(s)
	if s.Deletions == nil {
		s.Deletions = map[string]OrganizationDeletion{}
	}
	s.Deletions[id] = job
	s.PlatformEvents = append(s.PlatformEvents, PlatformEvent{
		Actor: actor, Target: id, Action: "organization.deletion.started", Reason: reason,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
	return job, nil
}

// BeginOrganizationDeletion revokes membership atomically with the durable
// snapshot. Repeating the request resumes interrupted module cleanup.
func (d *Directory) BeginOrganizationDeletion(
	ctx context.Context,
	actor, orgID, reason string,
) (OrganizationDeletion, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) < 3 || len(reason) > 300 {
		return OrganizationDeletion{}, invalid("provide a reason between 3 and 300 characters")
	}
	var job OrganizationDeletion
	err := d.Update(ctx, func(s *State) error {
		var e error
		job, e = s.freezeOrganization(actor, orgID, reason)
		return e
	})
	if err != nil || job.Ready {
		return job, err
	}
	if err = d.cleanModule(ctx, "consumers", job, job.revokeAccounts); err != nil {
		return job, err
	}
	if err = d.cleanModule(ctx, "mcp", job, job.removeMCP); err != nil {
		return job, err
	}
	if err = d.cleanModule(ctx, "secrets", job, job.removeSecrets); err != nil {
		return job, err
	}
	err = d.Update(ctx, func(s *State) error {
		if s.PlatformRoles[actor] != PlatformAdmin {
			return ErrForbidden
		}
		prior, ok := s.Deletions[orgID]
		if !ok {
			return ErrNotFound
		}
		if prior.Ready {
			job = prior
			return nil
		}
		job.Ready = true
		s.Deletions[orgID] = job
		return nil
	})
	return job, err
}

// A revision bump even on an empty module fences out writers that authorized
// against the pre-deletion identity projection before the freeze.
func (d *Directory) cleanModule(
	ctx context.Context,
	scope string,
	job OrganizationDeletion,
	apply func(*State) error,
) error {
	repo := d.Repo.Module(scope)
	for attempt := 0; attempt < 32; attempt++ {
		s, rev, err := repo.ReadOwned(ctx)
		if err != nil {
			return err
		}
		job.clearEvents(&s)
		if err = apply(&s); err != nil {
			return err
		}
		ok, err := repo.Swap(ctx, rev, s)
		if err != nil || ok {
			return err
		}
	}
	return errors.New("organization credentials changed concurrently, retry deletion")
}

func (job *OrganizationDeletion) revokeAccounts(s *State) error {
	for i, target := range job.Organizations {
		accounts := []string{}
		for id, a := range s.ServiceAccounts {
			if a.OrgID != target.ID {
				continue
			}
			if !slices.Contains(target.TeamIDs, a.TeamID) || id != a.ClientID {
				return errors.New("inconsistent service account ownership")
			}
			// Fence the provisioner's final write immediately. A Keycloak
			// create already in flight must settle before client removal.
			if a.Status == "provisioning" {
				created, err := time.Parse(time.RFC3339Nano, a.CreatedAt)
				if err != nil {
					created = time.Now().UTC()
				}
				a.OperationAt = created
			}
			a.Status = "revoked"
			s.ServiceAccounts[id] = a
			accounts = append(accounts, id)
		}
		slices.Sort(accounts)
		job.Organizations[i].AccountIDs = accounts
	}
	return nil
}

func (job OrganizationDeletion) removeAccounts(s *State) error {
	for _, target := range job.Organizations {
		for id, a := range s.ServiceAccounts {
			if a.OrgID != target.ID {
				continue
			}
			if a.Status != "revoked" || !slices.Contains(target.AccountIDs, id) {
				return errors.New("service account changed during deletion")
			}
			delete(s.ServiceAccounts, id)
		}
	}
	return nil
}

func (job OrganizationDeletion) removeMCP(s *State) error {
	for key := range s.MCPEnabled {
		team, _, _ := strings.Cut(key, "/")
		if job.includes("", team) {
			delete(s.MCPEnabled, key)
		}
	}
	for hash, cred := range s.MCPCredentials {
		if job.includes("", s.MCPConnections[cred.Connection].Team) {
			delete(s.MCPCredentials, hash)
		}
	}
	for id, c := range s.MCPConnections {
		if job.includes("", c.Team) {
			delete(s.MCPConnections, id)
		}
	}
	return nil
}

func (job OrganizationDeletion) removeSecrets(s *State) error {
	for key, secret := range s.Secrets {
		if job.includes("", secret.TeamID) {
			delete(s.Secrets, key)
		}
	}
	return nil
}

// FinishOrganizationDeletion removes external identities only after the other
// services have purged their data. Never delete realm-wide user identities.
func (d *Directory) FinishOrganizationDeletion(ctx context.Context, actor, orgID string) error {
	s, _, err := d.Repo.Module("identity").ReadOwned(ctx)
	if err != nil {
		return err
	}
	if actor == "" || s.PlatformRoles[actor] != PlatformAdmin {
		return ErrForbidden
	}
	job, ok := s.Deletions[orgID]
	if !ok {
		return nil
	}
	if !job.Ready {
		return errors.New("organization revocation incomplete")
	}
	accounts, _, err := d.Repo.Module("consumers").ReadOwned(ctx)
	if err != nil {
		return err
	}
	for _, target := range job.Organizations {
		for _, id := range target.AccountIDs {
			a, found := accounts.ServiceAccounts[id]
			if !found {
				continue
			}
			if a.OrgID != target.ID || a.ClientID != id || a.Status != "revoked" ||
				d.DeleteClient == nil {
				return errors.New("cannot remove service account identity")
			}
			if a.ProviderID == "" && time.Since(a.OperationAt) < time.Minute {
				return errors.New("service account provisioning in progress, retry deletion")
			}
			if err = d.DeleteClient(ctx, a); err != nil {
				return err
			}
		}
	}
	if err = d.cleanModule(ctx, "consumers", job, job.removeAccounts); err != nil {
		return err
	}
	return d.Update(ctx, func(s *State) error {
		if s.PlatformRoles[actor] != PlatformAdmin {
			return ErrForbidden
		}
		if _, found := s.Deletions[orgID]; !found {
			return nil
		}
		delete(s.Deletions, orgID)
		s.PlatformEvents = append(s.PlatformEvents, PlatformEvent{
			Actor: actor, Target: orgID, Action: "organization.deleted",
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		})
		return nil
	})
}
