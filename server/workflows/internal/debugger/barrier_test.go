package debugger

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestUnknownPaymentOutcomeBlocksRetry(t *testing.T) {
	db, err := store.New(t.TempDir())
	require.NoError(t, err)
	ctx := t.Context()
	now := time.Now()
	first := Pending{ID: "first", Node: "pay", Since: now}
	second := Pending{ID: "next", Node: "pay", Since: now}
	repo := db.DebugEffects()
	require.NoError(t, reserve(ctx, repo, "order", first))
	// A second session still sees the marker even if the first worker disappears.
	require.Error(t, reserve(ctx, db.DebugEffects(), "order", second))
	require.Error(t, Reconcile(ctx, repo, "order", "first", now))
	require.Error(t, Reconcile(ctx, repo, "order", "other", now.Add(3*time.Minute)))
	require.NoError(t, Reconcile(ctx, repo, "order", "first", now.Add(3*time.Minute)))
	require.NoError(t, reserve(ctx, repo, "order", second))
	require.Error(t, Reconcile(ctx, repo, "order", "first", now.Add(3*time.Minute)))
	require.NoError(t, reserve(ctx, repo, "different", first))
}
