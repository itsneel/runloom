// Package invitations delivers committed team invitations independently of HTTP requests.
package invitations

import (
	"context"
	"log"
	"time"

	"github.com/itsneel/runloom/auth/internal/access"
)

type Send func(context.Context, access.TeamInvitation) error

// Dispatch one message. Compare-and-swap the same identity metadata revision
// used by the membership grant. Never write through a Keycloak operation lease.
func dispatch(ctx context.Context, repo access.Repository, send Send) (bool, error) {
	state, rev, err := repo.ReadOwned(ctx)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	if state.IdentityLease != nil && now.Before(state.IdentityLease.ExpiresAt) {
		return false, nil
	}
	for id, invite := range state.TeamInvitations {
		if now.Before(invite.NextAttempt) {
			continue
		}
		invite.Attempts++
		invite.NextAttempt = now.Add(time.Minute << min(invite.Attempts-1, 6))
		state.TeamInvitations[id] = invite
		ok, err := repo.Swap(ctx, rev, state)
		if err != nil || !ok {
			return false, err
		}
		if err := send(ctx, invite); err != nil {
			return true, err
		}
		// A concurrent grant or unrelated update must not be lost during acknowledgement.
		for ctx.Err() == nil {
			state, rev, err = repo.ReadOwned(ctx)
			if err != nil {
				return false, err
			}
			current, exists := state.TeamInvitations[id]
			if !exists || current.Attempts != invite.Attempts {
				return true, nil
			}
			if state.IdentityLease != nil && time.Now().Before(state.IdentityLease.ExpiresAt) {
				select {
				case <-ctx.Done():
					return false, ctx.Err()
				case <-time.After(100 * time.Millisecond):
				}
				continue
			}
			delete(state.TeamInvitations, id)
			ok, err = repo.Swap(ctx, rev, state)
			if err != nil || ok {
				return true, err
			}
		}
		return false, ctx.Err()
	}
	return false, nil
}

func Run(ctx context.Context, repo access.Repository, send Send) {
	for ctx.Err() == nil {
		more, err := dispatch(ctx, repo, send)
		if err != nil && ctx.Err() == nil {
			log.Print(
				"team invitation email delivery deferred; check Auth SMTP settings and " +
					"provider availability",
			)
		}
		if more {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}
