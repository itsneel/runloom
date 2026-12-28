package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/itsneel/runloom/workflows/internal/access"
)

// EvictTeam stops run reconciliation before the organization store is removed.
func (g *Gateway) EvictTeam(ctx context.Context, team string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if t, ok := g.teams[team]; ok {
		t.server.Close()
		if err := t.backend.Close(ctx); err != nil {
			return err
		}
		delete(g.teams, team)
	}
	return nil
}

// PurgeTeamUploads removes only Runloom review uploads and callback tickets.
// Customer-managed storage is never traversed.
func (g *Gateway) PurgeTeamUploads(ctx context.Context, teams map[string]bool) error {
	for team := range teams {
		id, err := uuid.Parse(team)
		if err != nil || id.String() != team || id == uuid.Nil {
			return fmt.Errorf("invalid review team")
		}
		if err := g.Base.purgeReviewUploads(ctx, team); err != nil {
			return err
		}
	}
	for shard := range uploadShards {
		key := uploadKey(byte(shard))
		items, _, err := g.uploads(ctx, key)
		if err != nil {
			return err
		}
		for _, ticket := range items {
			if !teams[ticket.Scope.Team] {
				continue
			}
			if err := g.changeUploads(ctx, key, func(current map[string]uploadTicket) error {
				maps.DeleteFunc(
					current,
					func(_ string, t uploadTicket) bool { return teams[t.Scope.Team] },
				)
				return nil
			}); err != nil {
				return err
			}
			break
		}
	}
	return nil
}

func (s *Server) purgeReviewUploads(ctx context.Context, team string) error {
	mount := s.reviewMount(team)
	info, err := os.Lstat(mount)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("invalid review mount")
	}
	entries, err := os.ReadDir(mount)
	if err != nil {
		return err
	}
	// A dedicated PVC may be mounted here. Preserve its root and filesystem
	// metadata, removing run directories, legacy slots and interrupted uploads.
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		id, err := uuid.Parse(name)
		isRun := err == nil && id.String() == name
		isUpload := strings.HasPrefix(name, "review-") || strings.HasPrefix(name, ".upload-")
		if !entry.IsDir() || !isRun && !isUpload {
			continue
		}
		if err := os.RemoveAll(filepath.Join(mount, name)); err != nil {
			return err
		}
	}
	return nil
}

// Replicas that did not handle the purge also need to stop reconciling runs.
func (g *Gateway) evictMissingTeams(ctx context.Context, state access.State) {
	active := map[string]bool{}
	for _, org := range state.Orgs {
		for id := range org.Teams {
			active[id] = true
		}
	}
	g.mu.Lock()
	var expired []string
	for team := range g.teams {
		if !active[team] {
			expired = append(expired, team)
		}
	}
	g.mu.Unlock()
	for _, id := range expired {
		if err := g.EvictTeam(ctx, id); err != nil {
			log.Print("team eviction failed; will retry on next directory refresh")
		}
	}
}
