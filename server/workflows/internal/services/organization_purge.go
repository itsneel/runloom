package services

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/store"
)

type organizationPurge struct {
	OrgID      string   `json:"org_id"`
	TeamIDs    []string `json:"team_ids"`
	AccountIDs []string `json:"account_ids"`
}

func validUUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

func (q organizationPurge) valid() bool {
	if !validUUID(q.OrgID) {
		return false
	}
	for _, team := range q.TeamIDs {
		if !validUUID(team) {
			return false
		}
	}
	for _, account := range q.AccountIDs {
		id, ok := strings.CutPrefix(account, "runloom-sa-")
		if !ok || !validUUID(id) {
			return false
		}
	}
	return true
}

func (h *Internal) organizationPurge(w http.ResponseWriter, r *http.Request, role string) {
	if role != "auth" || config.Value("RUNLOOM_ORGANIZATION_DELETION_ENABLED") != "true" {
		reply(w, nil, access.ErrForbidden)
		return
	}
	var q organizationPurge
	if !decode(w, r, &q) {
		return
	}
	if !q.valid() {
		http.Error(w, "invalid purge target", http.StatusBadRequest)
		return
	}
	reply(w, struct{}{}, h.purgeOrganization(r.Context(), q))
}

func (h *Internal) purgeOrganization(ctx context.Context, q organizationPurge) error {
	if h.Namespaces == nil || h.Directory == nil || h.Gateway == nil || h.Root == nil ||
		h.Gateway.ConsumerStore == nil {
		return ErrUnavailable
	}
	teams := make(map[string]bool, len(q.TeamIDs))
	for _, id := range q.TeamIDs {
		teams[id] = true
	}
	// Auth records the deletion plan and removes the organization from the
	// active directory first. Reject targets still attached to a live tenant.
	state, err := h.purgeDirectory(ctx)
	if err != nil {
		return err
	}
	for id, org := range state.Orgs {
		if id == q.OrgID {
			return access.ErrForbidden
		}
		for team := range org.Teams {
			if teams[team] {
				return access.ErrForbidden
			}
		}
	}
	for _, id := range q.AccountIDs {
		if a, ok := state.ServiceAccounts[id]; ok && (a.OrgID != q.OrgID || !teams[a.TeamID]) {
			return access.ErrForbidden
		}
	}
	for _, team := range q.TeamIDs {
		if h.TeamPool != nil {
			if err := h.TeamPool.Evict(ctx, team); err != nil {
				return err
			}
		}
		if err := h.Gateway.EvictTeam(ctx, team); err != nil {
			return err
		}
	}
	if err := h.Namespaces.Delete(ctx, q.OrgID); err != nil {
		return err
	}
	if err := h.Gateway.PurgeTeamUploads(ctx, teams); err != nil {
		return err
	}
	if err := h.Gateway.ConsumerStore.Purge(ctx, q.TeamIDs, q.AccountIDs); err != nil {
		return err
	}
	for _, team := range q.TeamIDs {
		if err := store.PurgeTeam(ctx, h.Root, team); err != nil {
			return err
		}
	}
	return h.Directory.UpdateModule(ctx, "secrets", func(s *access.State) error {
		maps.DeleteFunc(
			s.Secrets,
			func(_ string, v access.StoredSecret) bool { return teams[v.TeamID] },
		)
		maps.DeleteFunc(
			s.Connections,
			func(_ string, v access.StoredConnection) bool { return teams[v.TeamID] },
		)
		maps.DeleteFunc(
			s.StorageConnections,
			func(_ string, v access.StoredStorageConnection) bool { return teams[v.TeamID] },
		)
		s.Events = slices.DeleteFunc(
			s.Events,
			func(event access.Event) bool { return event.OrgID == q.OrgID },
		)
		return nil
	})
}

func (h *Internal) purgeDirectory(ctx context.Context) (access.State, error) {
	if h.Directory == nil || h.Directory.Repo == nil {
		return access.State{}, ErrUnavailable
	}
	state, _, err := h.Directory.Repo.Module("identity").ReadOwned(ctx)
	if err != nil || state.Orgs == nil {
		return access.State{}, ErrUnavailable
	}
	return state, nil
}

// Opening a team adapter creates missing storage. Refuse stale internal
// requests after Auth removes a team from its directory.
func (h *Internal) checkActiveTeam(ctx context.Context, team string) error {
	if h.Role != "workflows" || config.Value("RUNLOOM_ORGANIZATION_DELETION_ENABLED") != "true" {
		return nil
	}
	state, err := h.purgeDirectory(ctx)
	if err != nil {
		return err
	}
	for _, org := range state.Orgs {
		if _, ok := org.Teams[team]; ok {
			return nil
		}
	}
	return store.ErrNotFound
}
