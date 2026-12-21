package store

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestMongoTeamPoolSharesClient(t *testing.T) {
	uri := os.Getenv("RUNLOOM_TEST_MONGODB_URL")
	if uri == "" {
		t.Skip("set RUNLOOM_TEST_MONGODB_URL for live MongoDB")
	}
	ctx := t.Context()
	name := "pool_" + uuid.NewString()
	root, err := Open(ctx, "mongodb", uri, name, "")
	require.NoError(t, err)
	defer func() { require.NoError(t, root.Close(context.Background())) }()
	owner, ok := root.(*MongoStore)
	require.True(t, ok)
	db := owner.database
	defer func() { require.NoError(t, db.Drop(context.Background())) }()
	open := TeamOpener(root, "mongodb", uri, name, "")
	first, second := uuid.NewString(), uuid.NewString()
	a, err := open(ctx, first)
	require.NoError(t, err)
	firstStore, ok := a.(*MongoStore)
	require.True(t, ok)
	require.Same(t, db.Client(), firstStore.client)
	pool := NewTeamPool(1, open)
	b, err := pool.Acquire(ctx, first)
	require.NoError(t, err)
	require.NoError(t, b.Close(ctx))
	c, err := pool.Acquire(ctx, second)
	require.NoError(t, err)
	require.NoError(t, c.Close(ctx))
	secondStore, ok := pool.entries[second].backend.(*MongoStore)
	require.True(t, ok)
	require.Same(t, db.Client(), secondStore.client)
	require.NotEqual(t, firstStore.projects.Name(), secondStore.projects.Name())
	require.NoError(t, pool.Close(ctx))
	require.True(t, a.Health(ctx))
	require.NoError(t, a.Close(ctx))
	require.True(t, root.Health(ctx))
	_, err = open(ctx, "invalid")
	require.Error(t, err)
}
