package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestManagerDeadlineBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	gate := model.ApprovalGate{
		TaskID: "invoice:1",
		Group:  "finance",
		DueAt:  now.Add(24 * time.Hour).Format(time.RFC3339Nano),
	}
	require.True(t, deadlineMatch(gate, "due-soon", now))
	require.False(t, deadlineMatch(gate, "due-soon", now.Add(-time.Second)))
	require.True(t, deadlineMatch(gate, "unassigned", now))
	gate.ClaimedBy = "reviewer"
	gate.ClaimUntil = now.Add(time.Minute).Format(time.RFC3339Nano)
	require.False(t, deadlineMatch(gate, "unassigned", now))
	require.True(t, deadlineMatch(gate, "unassigned", now.Add(time.Minute)))
	require.True(t, deadlineMatch(gate, "overdue", now.Add(24*time.Hour)))
	require.False(t, deadlineMatch(gate, "due-soon", now.Add(24*time.Hour)))
	gate.ExpiresAt = now.Format(time.RFC3339Nano)
	require.False(t, deadlineMatch(gate, "overdue", now.Add(25*time.Hour)))
	require.False(t, deadlineMatch(gate, "unassigned", now))
}
