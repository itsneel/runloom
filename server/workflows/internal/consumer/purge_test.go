package consumer

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPurgeAdmissions(t *testing.T) {
	for _, driver := range []string{"file", "postgres", "mongodb"} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			repo := openDriverRepo(t, driver, t.TempDir())
			team, other := uuid.NewString(), uuid.NewString()
			clients := map[string]string{
				team:  "runloom-sa-" + uuid.NewString(),
				other: "runloom-sa-" + uuid.NewString(),
			}
			keys := func(id, client string) []string {
				return []string{
					"payload_" + id + "-consumer-1",
					"payload_" + id + "-consumer-orphan",
					"ledger_" + client,
					"ledger_rate-" + client,
				}
			}
			for id, client := range clients {
				runID := id + "-consumer-1"
				_, _, err := repo.Reserve(ctx, client, Run{ID: runID, Status: "running"}, 2)
				require.NoError(t, err)
				ok, err := repo.Hit(ctx, client, 1, 1)
				require.NoError(t, err)
				require.True(t, ok)
				for _, key := range keys(id, client) {
					saved, err := repo.Swap(ctx, key, -1, NewLedger())
					require.NoError(t, err)
					require.True(t, saved)
				}
			}
			for range 2 {
				require.NoError(t, repo.Purge(ctx, []string{team}, []string{clients[team]}))
			}
			for id, client := range clients {
				_, found, err := repo.Get(ctx, client, id+"-consumer-1")
				require.NoError(t, err)
				require.Equal(t, id == other, found)
				allowed, err := repo.Hit(ctx, client, 1, 1)
				require.NoError(t, err)
				require.Equal(t, id == team, allowed)
				for _, key := range keys(id, client) {
					body := NewLedger()
					_, err := repo.Read(ctx, key, &body)
					if id == team {
						require.ErrorIs(t, err, ErrNotFound)
					} else {
						require.NoError(t, err)
					}
				}
			}
		})
	}
}
