package services

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/itsneel/runloom/workflows/internal/config"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestApplicationMongoLifecycle(t *testing.T) {
	uri := os.Getenv("RUNLOOM_TEST_MONGODB_URL")
	if uri == "" {
		t.Skip("set RUNLOOM_TEST_MONGODB_URL for live MongoDB")
	}
	ctx := t.Context()
	name := "app_pool_" + uuid.NewString()
	root, err := store.Open(ctx, "mongodb", uri, name, "")
	require.NoError(t, err)
	owner, ok := root.(*store.MongoStore)
	require.True(t, ok)
	db := owner.Database()
	closed := false
	defer func() {
		if !closed {
			require.NoError(t, root.Close(context.Background()))
		}
	}()
	defer func() {
		if !closed {
			require.NoError(t, db.Drop(context.Background()))
		}
	}()
	// No separate credentials are available to the borrowers.
	cfg := config.Settings{DatabaseDriver: "mongodb", DatabaseName: name}
	vault, err := OpenDirectory(ctx, root, cfg)
	require.NoError(t, err)
	ledger, err := openLedger(ctx, root, cfg)
	require.NoError(t, err)
	require.NoError(t, vault.Close(ctx))
	require.NoError(t, ledger.Close(ctx))
	require.True(t, root.Health(ctx))
	require.NoError(t, db.Drop(ctx))
	require.NoError(t, root.Close(ctx))
	closed = true
	require.ErrorIs(t, db.Client().Ping(ctx, nil), mongo.ErrClientDisconnected)
}
