package tests

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/access"
	"github.com/itsneel/runloom/workflows/internal/services"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func TestAuthoringPortOwnedByWorkflowAPIOnly(t *testing.T) {
	for _, role := range []string{"worker", "management", "auth", ""} {
		b := &services.Backend{Role: role}
		_, err := b.AuthoringReceipt(context.Background(), "id")
		require.ErrorIs(t, err, access.ErrForbidden)
		_, err = b.CommitAuthoring(context.Background(), store.AuthoringBatch{})
		require.ErrorIs(t, err, access.ErrForbidden)
	}
}
