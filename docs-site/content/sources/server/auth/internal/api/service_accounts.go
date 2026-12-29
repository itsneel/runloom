package api

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/auth/internal/access"
	"github.com/itsneel/runloom/auth/internal/consumer"
)

func accountEvent(s *access.State, a consumer.Account, actor, action string) {
	s.Events = append(
		s.Events,
		access.Event{
			OrgID:     a.OrgID,
			Actor:     actor,
			Action:    action,
			Target:    a.ClientID,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		},
	)
}

func newClientSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (g *Gateway) serviceAccounts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := principal(r)
	org, team := r.PathValue("org"), r.PathValue("team")
	state, _, err := g.Directory.Repo.Read(ctx)
	if err != nil {
		accessError(w, err)
		return
	}
	actualOrg, role := access.TeamRole(state, team, u.ID)
	if role != "admin" || org != actualOrg {
		accessError(w, access.ErrForbidden)
		return
	}
	if r.Method == "GET" {
		items := []consumer.Account{}
		for _, a := range state.ServiceAccounts {
			if a.TeamID == team {
				items = append(items, a)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt < items[j].CreatedAt })
		if r.URL.Query().Get("include_usage") == "true" {
			used := 0
			for _, a := range items {
				if a.Status != "revoked" {
					used++
				}
			}
			usage, err := teamCredentialUsage("RUNLOOM_MAX_SERVICE_ACCOUNTS_PER_TEAM", used)
			if err != nil {
				accessError(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"items": items, "usage": usage})
			return
		}
		writeJSON(w, 200, items)
		return
	}
	action := r.PathValue("action")
	if action != "revoke" && action != "retry-cleanup" &&
		!g.requireStepUp(w, r, "serviceAccounts") {
		return
	}
	if g.ConsumerProvider == nil {
		writeJSON(
			w,
			http.StatusServiceUnavailable,
			map[string]string{"detail": "Service-account provisioning is not configured in Auth."},
		)
		return
	}
	var policy consumer.Policy
	if r.PathValue("action") == "" {
		if err = decodeJSON(w, r, &policy); err == nil {
			if policy.AllWorkflows {
				policy.Grants = []consumer.Grant{}
			}
			err = policy.Validate()
		}
		if err != nil {
			writeError(w, 422, err)
			return
		}
		tenant, err := g.tenant(ctx, team)
		if err != nil {
			accessError(w, err)
			return
		}
		for _, grant := range policy.Grants {
			for _, version := range grant.Versions {
				d, err := tenant.backend.Get(grant.DefinitionID, &version)
				if err != nil || d.Kind == "child" {
					writeError(
						w,
						422,
						fmt.Errorf(
							"grants must reference an available main workflow version in this team",
						),
					)
					return
				}
			}
		}
	}
	id := r.PathValue("account")
	if r.Method == "POST" && id == "" {
		secret, err := newClientSecret()
		if err != nil {
			accessError(w, err)
			return
		}
		policy.ApplyRunDataDefaults(nil)
		a := consumer.Account{
			Policy:     policy,
			ClientID:   "runloom-sa-" + uuid.NewString(),
			OrgID:      org,
			TeamID:     team,
			Generation: uuid.NewString(),
			Status:     "provisioning",
			CreatedAt:  time.Now().UTC().Format(time.RFC3339Nano),
		}
		err = g.Directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
			_, role := access.TeamRole(*s, team, u.ID)
			if role != "admin" {
				return access.ErrForbidden
			}
			if err := access.CheckCredentialLimit(
				"RUNLOOM_MAX_SERVICE_ACCOUNTS_PER_TEAM",
				"service accounts",
				s.ServiceAccounts,
				func(existing consumer.Account) bool {
					return existing.TeamID == team && existing.Status != "revoked"
				},
			); err != nil {
				return err
			}
			s.ServiceAccounts[a.ClientID] = a
			accountEvent(s, a, u.ID, "service_account.created")
			return nil
		})
		if err != nil {
			accessError(w, err)
			return
		}
		providerID, subject, providerErr := g.ConsumerProvider.Create(
			ctx,
			a.ClientID,
			a.Generation,
			secret,
			a.Scopes,
		)
		err = g.Directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
			current := s.ServiceAccounts[a.ClientID]
			if current.Status != "provisioning" {
				return access.ErrForbidden
			}
			current.ProviderID, current.Subject = providerID, subject
			current.Status = "active"
			if providerErr != nil {
				current.Status = "provisioning_failed"
			}
			s.ServiceAccounts[a.ClientID] = current
			a = current
			return nil
		})
		if err != nil {
			writeJSON(
				w,
				http.StatusServiceUnavailable,
				map[string]string{
					"detail": "Auth could not finalize the service-account record. Refresh the " +
						"account list and revoke the incomplete account before retrying.",
				},
			)
			return
		}
		if providerErr != nil {
			writeJSON(
				w,
				http.StatusServiceUnavailable,
				map[string]string{
					"detail": consumer.ProvisioningDetail(
						providerErr,
					) + ". Refresh the account list and revoke the failed account before retrying.",
				},
			)
			return
		}
		writeJSON(
			w,
			201,
			map[string]any{"account": a, "client_id": a.ClientID, "client_secret": secret},
		)
		return
	}
	a, ok := state.ServiceAccounts[id]
	if !ok || a.TeamID != team {
		accessError(w, access.ErrNotFound)
		return
	}
	if r.Method == "PUT" {
		scopesImmutable := errors.New(
			"scopes cannot be changed after creation; create a new service account to use " +
				"different scopes",
		)
		err = g.Directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
			current := s.ServiceAccounts[id]
			_, role := access.TeamRole(*s, team, u.ID)
			if role != "admin" || current.Status != "active" {
				return access.ErrForbidden
			}
			// Compare scope sets inside the transaction; ordering is not a permission change.
			requested, existing := slices.Clone(policy.Scopes), slices.Clone(current.Scopes)
			slices.Sort(requested)
			slices.Sort(existing)
			if !slices.Equal(slices.Compact(requested), slices.Compact(existing)) {
				return scopesImmutable
			}
			policy.Scopes = current.Scopes
			policy.ApplyRunDataDefaults(current.Grants)
			current.Policy = policy
			s.ServiceAccounts[id] = current
			accountEvent(s, current, u.ID, "service_account.policy_updated")
			return nil
		})
		if errors.Is(err, scopesImmutable) {
			writeError(w, 422, err)
			return
		}
		if err != nil {
			accessError(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"updated": true})
		return
	}
	if action == "revoke" || action == "retry-cleanup" {
		g.revokeServiceAccount(w, r, a, u.ID, action == "retry-cleanup")
		return
	}
	if action != "rotate" {
		writeError(w, 404, fmt.Errorf("action not found"))
		return
	}
	if !a.ExecutionOnly() && !a.MCPOnly() {
		writeError(
			w,
			422,
			fmt.Errorf("replace this mixed service account before rotating credentials"),
		)
		return
	}
	generation := uuid.NewString()
	secret, err := newClientSecret()
	if err != nil {
		accessError(w, err)
		return
	}
	err = g.Directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		current := s.ServiceAccounts[id]
		_, role := access.TeamRole(*s, team, u.ID)
		if role != "admin" {
			return access.ErrForbidden
		}
		staleRotation := current.Status == "rotating" &&
			time.Since(current.OperationAt) > time.Minute
		if current.ProviderID == "" || current.Subject == "" ||
			(current.Status != "active" && current.Status != "rotation_failed" && !staleRotation) {
			return &access.ValidationError{Message: "account is not ready for rotation"}
		}
		current.Generation = generation
		current.OperationAt = time.Now().UTC()
		current.Status = "rotating"
		s.ServiceAccounts[id] = current
		a = current
		accountEvent(s, a, u.ID, "service_account."+action)
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	providerErr := g.ConsumerProvider.Rotate(ctx, a.ProviderID, generation, secret, a.Scopes)
	err = g.Directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		current := s.ServiceAccounts[id]
		if current.Status != "rotating" || current.Generation != generation {
			return access.ErrForbidden
		}
		current.Status = "active"
		if providerErr != nil {
			current.Status = "rotation_failed"
		}
		s.ServiceAccounts[id] = current
		a = current
		return nil
	})
	if err != nil || providerErr != nil {
		writeError(w, 503, fmt.Errorf("rotation incomplete; account is blocked, retry rotation"))
		return
	}
	writeJSON(
		w,
		200,
		map[string]any{"account": a, "client_id": a.ClientID, "client_secret": secret},
	)
}

func (g *Gateway) revokeServiceAccount(
	w http.ResponseWriter,
	r *http.Request,
	account consumer.Account,
	actor string,
	retry bool,
) {
	ctx := r.Context()
	conflict := errors.New("service account has already been revoked")
	if retry {
		conflict = errors.New("provider cleanup is complete or already in progress")
	}
	// The persisted lease permits recovery after a stopped process without two
	// admins disabling the same client concurrently during normal operation.
	started := time.Now().UTC().Truncate(time.Millisecond)
	err := g.Directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		current, ok := s.ServiceAccounts[account.ClientID]
		if !ok || current.TeamID != account.TeamID {
			return access.ErrNotFound
		}
		_, role := access.TeamRole(*s, current.TeamID, actor)
		if role != "admin" {
			return access.ErrForbidden
		}
		if retry {
			stale := current.Status == "revoking" && started.Sub(current.OperationAt) >= time.Minute
			if current.Status != "cleanup_failed" && !stale {
				return conflict
			}
		} else {
			switch current.Status {
			case "revoked", "revoking", "cleanup_failed":
				return conflict
			}
			current.Generation = uuid.NewString()
			accountEvent(s, current, actor, "service_account.revoke")
		}
		current.OperationAt = started
		current.Status = "revoking"
		s.ServiceAccounts[current.ClientID] = current
		account = current
		return nil
	})
	if errors.Is(err, conflict) {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		accessError(w, err)
		return
	}
	disabled := account.ProviderID == "" ||
		g.ConsumerProvider.Disable(ctx, account.ProviderID) == nil
	err = g.Directory.UpdateModule(ctx, "consumers", func(s *access.State) error {
		current := s.ServiceAccounts[account.ClientID]
		if current.Status != "revoking" || !current.OperationAt.Equal(started) ||
			current.Generation != account.Generation {
			return conflict
		}
		current.Status = "revoked"
		if !disabled {
			current.Status = "cleanup_failed"
		}
		s.ServiceAccounts[current.ClientID] = current
		return nil
	})
	if err != nil {
		accessError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": true, "provider_disabled": disabled})
}
