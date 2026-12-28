package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/auth/internal/access"
)

// The platform gateway already verified the human subject, MFA and authentication age.
// Begin checks the role again in the same transaction that freezes the tenant.
func (g *Gateway) deleteOrganization(w http.ResponseWriter, r *http.Request) {
	actor, id := principal(r).ID, r.PathValue("org")
	if g.PurgeOrganization == nil {
		accessError(w, access.ErrForbidden)
		return
	}
	s, ok := g.platformState(w, r, "platform.organizations.configure")
	if !ok {
		return
	}
	if s.PlatformRoles[actor] != access.PlatformAdmin {
		accessError(w, access.ErrForbidden)
		return
	}
	var input struct {
		Confirm string `json:"confirm_id"`
		Reason  string `json:"reason"`
	}
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil || parsed.String() != id ||
		decodeJSON(w, r, &input) != nil ||
		input.Confirm != id {
		writeError(w, 400, errors.New("confirm the exact organization ID"))
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if len(input.Reason) < 3 || len(input.Reason) > 300 {
		writeError(w, 400, errors.New("provide a reason between 3 and 300 bytes"))
		return
	}
	job, err := g.Directory.BeginOrganizationDeletion(r.Context(), actor, id, input.Reason)
	if err != nil {
		accessError(w, err)
		return
	}
	// A browser disconnect must not interrupt cleanup. On restart the durable
	// snapshot is still visible for an authenticated administrator to retry.
	done := g.startDeletion(r.Context(), actor, job)
	select {
	case err := <-done:
		if err != nil {
			writeJSON(
				w,
				503,
				map[string]string{
					"detail": "Deletion pending. Check service health and retry cleanup.",
				},
			)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "deleted"})
	case <-time.After(2 * time.Second):
		writeJSON(w, 202, map[string]string{"status": "pending"})
	case <-r.Context().Done():
	}
}

func (g *Gateway) startDeletion(
	parent context.Context,
	actor string,
	job access.OrganizationDeletion,
) <-chan error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.purges[job.ID] != nil {
		return nil
	}
	if g.purges == nil {
		g.purges = make(map[string]context.CancelFunc)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 10*time.Minute)
	g.purges[job.ID] = cancel
	done := make(chan error, 1)
	g.purgeTasks.Go(func() {
		defer cancel()
		err := g.purgeTargets(ctx, actor, job)
		g.mu.Lock()
		delete(g.purges, job.ID)
		g.mu.Unlock()
		done <- err
	})
	return done
}

func (g *Gateway) purgeTargets(
	ctx context.Context,
	actor string,
	job access.OrganizationDeletion,
) error {
	for pass := 0; pass < 2; pass++ {
		if pass == 1 {
			if g.DeletionSweepDelay <= 0 {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(g.DeletionSweepDelay):
			}
		}
		for _, target := range job.Organizations {
			if err := g.PurgeOrganization(ctx, target); err != nil {
				return err
			}
		}
	}
	return g.Directory.FinishOrganizationDeletion(ctx, actor, job.ID)
}
