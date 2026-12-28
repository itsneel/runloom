package store

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/management/internal/prompts"
	"github.com/itsneel/runloom/management/internal/usage"
)

func TestPurgeTeamIsolation(t *testing.T) {
	for driver, env := range map[string]string{
		"file":     "",
		"postgres": "RUNLOOM_TEST_POSTGRES_URL",
		"mongodb":  "RUNLOOM_TEST_MONGODB_URL",
	} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			url := os.Getenv(env)
			if env != "" && url == "" {
				t.Skip("disposable database not configured")
			}
			dir := t.TempDir()
			const database = "runloom_management_team_test"
			root, err := Open(ctx, driver, url, database, dir)
			require.NoError(t, err)
			defer func() { require.NoError(t, root.Close(ctx)) }()
			open := TeamOpener(root, driver, url, database, dir)
			target, other := uuid.NewString(), uuid.NewString()
			for _, team := range []string{target, other} {
				defer func() { require.NoError(t, PurgeTeam(ctx, root, team)) }()
				b, err := open(ctx, team)
				require.NoError(t, err)
				_, err = b.SavePrompt(ctx, prompts.Entry{
					ID: "welcome", Name: "Welcome", Template: prompts.Template{Text: "Hello"},
				}, true, "author")
				require.NoError(t, err)
				_, err = b.BeginUsage(ctx, usage.Entry{ID: uuid.NewString(), Status: "pending"})
				require.NoError(t, err)
				require.NoError(t, b.Close(ctx))
			}
			require.Error(t, PurgeTeam(ctx, root, "../"))
			for range 2 {
				require.NoError(t, PurgeTeam(ctx, root, target))
			}
			for team, want := range map[string]int{target: 0, other: 1} {
				b, err := open(ctx, team)
				require.NoError(t, err)
				library, err := b.ListPrompts(ctx)
				require.NoError(t, err)
				require.Len(t, library, want)
				entries, err := b.QueryUsage(ctx, usage.Filter{All: true})
				require.NoError(t, err)
				require.Len(t, entries, want)
				require.NoError(t, b.Close(ctx))
			}
		})
	}
}
