package store

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestConfigurationReservationsAndSnapshots(t *testing.T) {
	b, err := New(t.TempDir())
	require.NoError(t, err)
	verifyConfigurationReservationsAndSnapshots(t, b, b)
	// Simulate imported snapshots with no draft. Public deletion correctly
	// refuses to delete definitions with published versions.
	require.NoError(t, os.Remove(b.draftPath("orders")))
	checkSpotlightVersion(t, b, "orders", "published two")
}

func verifyConfigurationReservationsAndSnapshots(t *testing.T, first, second Backend) {
	t.Helper()
	ctx := t.Context()
	write, err := first.BeginDefinitionWrite(ctx, "orders", "admin", "")
	require.NoError(t, err)
	_, err = second.BeginConfigurationDelete(ctx)
	require.ErrorIs(t, err, ErrConfigurationBusy)
	require.NoError(t, write())
	release, err := second.BeginConfigurationDelete(ctx)
	require.NoError(t, err)
	_, err = first.BeginDefinitionWrite(ctx, "new-workflow", "admin", "")
	require.ErrorIs(t, err, ErrConfigurationBusy)
	_, err = first.BeginConfigurationDelete(ctx)
	require.ErrorIs(t, err, ErrConfigurationBusy)
	require.NoError(t, release())
	d := model.Definition{
		SchemaVersion: "1.0",
		ID:            "orders",
		Name:          "old draft",
		Steps:         []model.Step{{ID: "done", Type: "end"}},
	}
	for _, name := range []string{
		"obsolete draft",
		"published one",
		"published two",
		"current draft",
	} {
		d.Name = name
		_, err = first.SaveDraft(d)
		require.NoError(t, err)
		if name == "published one" || name == "published two" {
			_, err = first.Publish(d.ID)
			require.NoError(t, err)
		}
	}
	versions := map[int]string{}
	require.NoError(t, second.VisitDefinitions(ctx, func(value model.Definition) error {
		if value.ID == d.ID {
			versions[value.Version] = value.Name
		}
		return nil
	}))
	require.Equal(
		t,
		map[int]string{0: "current draft", 1: "published one", 2: "published two"},
		versions,
	)
	checkSpotlightVersion(t, second, d.ID, "current draft")
}

func checkSpotlightVersion(t *testing.T, second Backend, id, expected string) {
	t.Helper()
	var names []string
	require.NoError(
		t,
		second.VisitCurrentDefinitions(t.Context(), func(value model.Definition) error {
			if value.ID == id {
				names = append(names, value.Name)
			}
			return nil
		}),
	)
	require.Equal(t, []string{expected}, names)
}
