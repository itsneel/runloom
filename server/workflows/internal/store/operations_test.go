package store

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/recordset"
)

func TestOperationsReservation(t *testing.T) {
	for _, driver := range []string{"file", "postgres", "mongodb"} {
		t.Run(driver, func(t *testing.T) {
			ctx := t.Context()
			var b Backend
			var err error
			switch driver {
			case "file":
				b, err = New(t.TempDir())
			case "postgres":
				if os.Getenv("RUNLOOM_TEST_POSTGRES_URL") == "" {
					t.Skip("opt-in PostgreSQL")
				}
				b, err = NewPostgresTeam(
					ctx,
					os.Getenv("RUNLOOM_TEST_POSTGRES_URL"),
					"operations_"+uuid.NewString()[:8],
				)
			case "mongodb":
				if os.Getenv("RUNLOOM_TEST_MONGODB_URL") == "" {
					t.Skip("opt-in MongoDB")
				}
				b, err = NewMongoTeam(
					ctx,
					os.Getenv("RUNLOOM_TEST_MONGODB_URL"),
					"runloom_operations_tests",
					uuid.NewString()+"_",
				)
			}
			require.NoError(t, err)
			defer b.Close(ctx)
			repo := b.Operations()
			_, rev, err := repo.Read(ctx)
			require.NoError(t, err)
			rows := recordset.Records{"actions/map/a": []byte(`{"status":"dispatching"}`)}
			won, err := repo.Swap(ctx, rev, rows)
			require.NoError(t, err)
			require.True(t, won)
			won, err = b.Operations().Swap(ctx, rev, recordset.Records{})
			require.NoError(t, err)
			require.False(t, won)
			got, _, err := b.Operations().Read(ctx)
			require.NoError(t, err)
			require.JSONEq(t, string(rows["actions/map/a"]), string(got["actions/map/a"]))
		})
	}
}
