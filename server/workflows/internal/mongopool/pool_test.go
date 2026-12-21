package mongopool

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// Hold five live checkouts and prove that a sixth operation waits, then reuses a slot.
func TestApplicationPoolWaitsAtLimit(t *testing.T) {
	uri := os.Getenv("RUNLOOM_TEST_MONGODB_URL")
	if uri == "" {
		t.Skip("set RUNLOOM_TEST_MONGODB_URL for live MongoDB")
	}
	t.Setenv("RUNLOOM_MONGODB_MAX_POOL_SIZE", "5")
	opts := Options(uri)
	require.Equal(t, uint64(5), *opts.MaxPoolSize)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	started := make(chan struct{}, 6)
	release := make(chan struct{})
	opts.SetMonitor(
		&event.CommandMonitor{Started: func(ctx context.Context, e *event.CommandStartedEvent) {
			if e.CommandName == "ping" {
				started <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
		}},
	)
	client, err := mongo.Connect(opts)
	require.NoError(t, err)
	defer client.Disconnect(context.Background())
	defer close(release)
	done := make(chan error, 6)
	for range 5 {
		go func() { done <- client.Ping(ctx, nil) }()
	}
	for range 5 {
		select {
		case <-started:
		case err := <-done:
			t.Fatalf("ping returned before release: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	blocked, stop := context.WithTimeout(ctx, 250*time.Millisecond)
	defer stop()
	require.ErrorIs(t, client.Ping(blocked, nil), context.DeadlineExceeded)
	require.Empty(t, started)
	go func() { done <- client.Ping(ctx, nil) }()
	select {
	case release <- struct{}{}:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	for range 5 {
		select {
		case release <- struct{}{}:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	for range 6 {
		require.NoError(t, <-done)
	}
}

func TestApplicationPoolOptions(t *testing.T) {
	t.Setenv("RUNLOOM_WORKER_HEALTH_ADDRESS", "")
	t.Setenv("RUNLOOM_MONGODB_MAX_POOL_SIZE", "3")
	opts := Options("mongodb://localhost/?maxPoolSize=100")
	require.Equal(t, "runloom-workflows", *opts.AppName)
	require.Equal(t, uint64(3), *opts.MaxPoolSize)
	t.Setenv("RUNLOOM_WORKER_HEALTH_ADDRESS", ":8081")
	require.Equal(t, "runloom-worker", *Options("mongodb://localhost").AppName)
	opts = Options("mongodb://localhost/?appName=operator&maxPoolSize=1")
	require.Equal(t, "operator", *opts.AppName)
	require.Equal(t, uint64(1), *opts.MaxPoolSize)
}
