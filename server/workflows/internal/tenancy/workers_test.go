package tenancy

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

type cachedWorker struct {
	worker.Worker
	stops int
}

type cachedClient struct {
	client.Client
	closes int
}

func (w *cachedWorker) Stop() { w.stops++ }

func (c *cachedClient) Close() { c.closes++ }

func TestPurgeStopsOnlyRemovedNamespaceWorkers(t *testing.T) {
	old, keep := new(cachedWorker), new(cachedWorker)
	oldClient, keepClient := new(cachedClient), new(cachedClient)
	active := workerSet{
		"old":  {worker: old, client: oldClient},
		"keep": {worker: keep, client: keepClient},
	}
	for range 2 {
		active.stopMissing([]string{"keep"})
	}
	require.Equal(t, 1, old.stops)
	require.Equal(t, 1, oldClient.closes)
	require.Zero(t, keep.stops)
	require.Zero(t, keepClient.closes)
	require.Len(t, active, 1)
}
