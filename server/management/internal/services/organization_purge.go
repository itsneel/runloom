package services

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/management/internal/access"
	"github.com/itsneel/runloom/management/internal/config"
	"github.com/itsneel/runloom/management/internal/store"
)

type organizationPurge struct {
	OrgID      string   `json:"org_id"`
	TeamIDs    []string `json:"team_ids"`
	AccountIDs []string `json:"account_ids"`
}

func (p organizationPurge) valid() bool {
	validID := func(value string) bool {
		id, err := uuid.Parse(value)
		return err == nil && id != uuid.Nil && id.String() == value
	}
	if !validID(p.OrgID) {
		return false
	}
	for _, team := range p.TeamIDs {
		if !validID(team) {
			return false
		}
	}
	for _, account := range p.AccountIDs {
		id, ok := strings.CutPrefix(account, "runloom-sa-")
		if !ok || !validID(id) {
			return false
		}
	}
	return true
}

func (h *Internal) purgeOrganization(w http.ResponseWriter, r *http.Request, caller string) {
	if caller != "auth" || config.Value("RUNLOOM_ORGANIZATION_DELETION_ENABLED") != "true" {
		reply(w, nil, access.ErrForbidden)
		return
	}
	var p organizationPurge
	if !decode(w, r, &p) {
		return
	}
	if !p.valid() {
		http.Error(w, "invalid organization purge", http.StatusBadRequest)
		return
	}
	reply(w, struct{}{}, h.purgeTeams(r.Context(), p))
}

// Auth freezes membership before cleanup. Refuse the entire request if
// any target still belongs to an active organization.
func (h *Internal) purgeTeams(ctx context.Context, p organizationPurge) error {
	if h.Directory == nil || h.TeamPool == nil || h.Gateway == nil || h.Root == nil {
		return ErrUnavailable
	}
	state, _, err := h.Directory.Repo.Module("identity").ReadOwned(ctx)
	if err != nil || state.Orgs == nil {
		return ErrUnavailable
	}
	teams := make(map[string]bool, len(p.TeamIDs))
	for _, team := range p.TeamIDs {
		teams[team] = true
	}
	for id, org := range state.Orgs {
		if id == p.OrgID {
			return access.ErrForbidden
		}
		for team := range org.Teams {
			if teams[team] {
				return access.ErrForbidden
			}
		}
	}
	for _, team := range p.TeamIDs {
		if err := h.TeamPool.Evict(ctx, team); err != nil {
			return err
		}
		if err := h.Gateway.EvictTeam(ctx, team); err != nil {
			return err
		}
	}
	for _, team := range p.TeamIDs {
		if err := store.PurgeTeam(ctx, h.Root, team); err != nil {
			return err
		}
	}
	return nil
}
