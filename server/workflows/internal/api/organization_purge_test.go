package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/consumer"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestPurgeTeamFilesAndUploadTickets(t *testing.T) {
	root := t.TempDir()
	ctx := t.Context()
	team, other := uuid.NewString(), uuid.NewString()
	ledger, err := consumer.Open(ctx, "file", "", "", root)
	require.NoError(t, err)
	g := &Gateway{ConsumerStore: ledger, Base: &Server{reviewUploadsRoot: root}}
	run := uuid.NewString()
	for _, id := range []string{team, other} {
		for _, dir := range []string{".upload-tmp", "review-legacy", run, "lost+found"} {
			require.NoError(t, os.MkdirAll(filepath.Join(root, id, dir), 0o700))
		}
	}
	require.NoError(
		t,
		g.changeUploads(ctx, uploadKey(7), func(items map[string]uploadTicket) error {
			items["mine"] = uploadTicket{Scope: uploadScope{Team: team}}
			items["other"] = uploadTicket{Scope: uploadScope{Team: other}}
			return nil
		}),
	)
	for range 2 {
		require.NoError(t, g.PurgeTeamUploads(ctx, map[string]bool{team: true}))
	}
	require.DirExists(t, filepath.Join(root, team, "lost+found"))
	for _, dir := range []string{".upload-tmp", "review-legacy", run} {
		require.NoDirExists(t, filepath.Join(root, team, dir))
		require.DirExists(t, filepath.Join(root, other, dir))
	}
	items, _, err := g.uploads(ctx, uploadKey(7))
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Contains(t, items, "other")
}

func TestPurgeEvictsMissingTeamsOnOtherReplicas(t *testing.T) {
	backend, err := store.New(t.TempDir())
	require.NoError(t, err)
	other := New(backend, nil, "queue")
	mine := New(backend, nil, "queue")
	defer other.Close()
	g := &Gateway{teams: map[string]tenantServer{
		"missing": {server: mine, backend: backend},
		"other":   {server: other, backend: backend},
	}}
	s := access.NewState()
	s.Orgs["org"] = access.Organization{Teams: map[string]access.Team{"other": {ID: "other"}}}
	g.evictMissingTeams(t.Context(), s)
	require.Len(t, g.teams, 1)
	require.Contains(t, g.teams, "other")
	select {
	case <-mine.done:
	default:
		t.Error("evicted team still reconciling")
	}
}
