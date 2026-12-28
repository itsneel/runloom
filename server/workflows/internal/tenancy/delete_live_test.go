package tenancy

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	enums "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"github.com/itsneel/runloom/workflows/internal/config"
)

// Use only an isolated local Temporal dev server. No deployment namespace or
// workflow ID is accepted as input to this destructive integration test.
func TestDeleteNamespaceLive(t *testing.T) {
	address := os.Getenv("RUNLOOM_TEST_PURGE_TEMPORAL_ADDRESS")
	if address == "" {
		t.Skip("disposable Temporal not configured")
	}
	host, _, err := net.SplitHostPort(address)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", host)
	cluster, err := client.Dial(client.Options{HostPort: address})
	require.NoError(t, err)
	defer cluster.Close()
	p, err := New(
		cluster,
		config.Settings{
			TemporalAddress:         address,
			TemporalNamespacePrefix: "purge-test",
			TemporalRetentionDays:   1,
		},
	)
	require.NoError(t, err)
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	org := uuid.NewString()
	c, _, err := p.Ensure(ctx, org)
	require.NoError(t, err)
	run, err := c.ExecuteWorkflow(
		ctx,
		client.StartWorkflowOptions{ID: uuid.NewString(), TaskQueue: "purge-test"},
		"AwaitPurge",
	)
	require.NoError(t, err)
	desc, err := c.DescribeWorkflowExecution(ctx, run.GetID(), run.GetRunID())
	require.NoError(t, err)
	require.Equal(
		t,
		enums.WORKFLOW_EXECUTION_STATUS_RUNNING,
		desc.GetWorkflowExecutionInfo().GetStatus(),
	)
	require.NoError(t, p.Delete(ctx, org))
	require.Eventually(t, func() bool {
		_, err := p.Existing(ctx, org)
		var missing *serviceerror.NamespaceNotFound
		return errors.As(err, &missing)
	}, 30*time.Second, 250*time.Millisecond)
	require.NoError(t, p.Delete(ctx, org))
}
