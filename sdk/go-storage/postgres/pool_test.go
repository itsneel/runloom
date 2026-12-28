package postgres

import (
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestApplicationPools(t *testing.T) {
	for _, tc := range []struct {
		open func(string) (*sql.DB, error)
		max  int
	}{{OpenAccess, 4}, {OpenConsumer, 16}, {OpenStore, 20}} {
		db, err := tc.open("postgres://localhost/example")
		require.NoError(t, err)
		require.Equal(t, tc.max, db.Stats().MaxOpenConnections)
		require.NoError(t, db.Close())
	}
}

func TestNativePoolKeepsURIOptions(t *testing.T) {
	pool, err := OpenNative(t.Context(), "postgres://localhost/example?pool_max_conns=3")
	require.NoError(t, err)
	defer pool.Close()
	require.Equal(t, int32(3), pool.Config().MaxConns)
}

func TestTeamPoolsAreIsolated(t *testing.T) {
	uri := os.Getenv("RUNLOOM_TEST_POSTGRES_URL")
	if uri == "" {
		t.Skip("disposable PostgreSQL URL not configured")
	}
	ctx := t.Context()
	prefix := fmt.Sprintf("storage_test_%d_", time.Now().UnixNano())
	for _, suffix := range []string{"a", "b"} {
		schema := prefix + suffix
		db, err := OpenTeam(ctx, uri, schema)
		require.NoError(t, err)
		require.Equal(t, 4, db.Stats().MaxOpenConnections)
		var active string
		err = db.QueryRowContext(ctx, "SHOW search_path").Scan(&active)
		require.NoError(t, err)
		require.Equal(t, schema, active)
		_, err = db.ExecContext(ctx, "CREATE TABLE example (id int)")
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
		require.NoError(t, db.Close())
	}
}
