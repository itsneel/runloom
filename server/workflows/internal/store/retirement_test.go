package store

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestWorkflowRetirement(t *testing.T) {
	for _, driver := range []string{"file", "postgres", "mongodb"} {
		t.Run(driver, func(t *testing.T) {
			url := os.Getenv(
				map[string]string{
					"postgres": "RUNLOOM_TEST_POSTGRES_URL",
					"mongodb":  "RUNLOOM_TEST_MONGODB_URL",
				}[driver],
			)
			if driver != "file" && url == "" {
				t.Skip("local database fixture required")
			}
			team, dir := uuid.NewString(), t.TempDir()
			open := func() Backend {
				b, err := OpenTeam(t.Context(), driver, url, "runloom_retirement_tests", dir, team)
				require.NoError(t, err)
				return b
			}
			b := open()
			d := model.Definition{
				ID:            "review",
				Name:          "Review",
				SchemaVersion: "1.0",
				Steps:         []model.Step{{ID: "finish", Type: "end"}},
			}
			_, err := b.SaveDraft(d)
			require.NoError(t, err)
			for i := range 2 {
				d.Description = fmt.Sprintf("Revision %d", i)
				_, err = b.SaveDraft(d)
				require.NoError(t, err)
				_, err = b.Publish(d.ID)
				require.NoError(t, err)
			}
			again, created, err := b.PublishWithCommit(
				d.ID,
				CommitMeta{Actor: "different-editor", Message: "Retry publish"},
			)
			require.NoError(t, err)
			require.False(t, created)
			require.Equal(t, 2, again.Version)
			history, err := b.ListPublishes(d.ID)
			require.NoError(t, err)
			require.Len(t, history, 2)
			require.ErrorIs(t, b.RetirePublished(t.Context(), d.ID, 1), ErrReleaseChanged)
			require.NoError(t, b.RetirePublished(t.Context(), d.ID, 2))
			require.NoError(t, b.Close(context.Background()))
			b = open()
			defer b.Close(context.Background())
			before, err := b.Retirements(t.Context())
			require.NoError(t, err)
			require.False(t, before[d.ID].IsZero())
			require.NoError(t, b.RetirePublished(t.Context(), d.ID, 2))
			d.Description = "Changed after retirement"
			_, err = b.SaveDraft(d)
			require.ErrorIs(t, err, ErrRetired)
			_, err = b.Publish(d.ID)
			require.ErrorIs(t, err, ErrRetired)
			_, _, err = b.RestoreCommit(d.ID, history[0].CommitID, CommitMeta{})
			require.ErrorIs(t, err, ErrRetired)
			require.ErrorIs(t, b.AssignProject(t.Context(), d.ID, "default"), ErrRetired)
			_, err = b.ChangeEditLock(
				t.Context(),
				d.ID,
				"user",
				"User",
				uuid.NewString(),
				"acquire",
			)
			require.ErrorIs(t, err, ErrRetired)
			_, err = b.BeginDefinitionWrite(t.Context(), d.ID, "user", "")
			require.ErrorIs(t, err, ErrRetired)
			for v := 0; v <= 2; v++ {
				snapshot, err := b.Get(d.ID, &v)
				require.NoError(t, err)
				require.Equal(t, v, snapshot.Version)
			}
			summaries, err := b.List()
			require.NoError(t, err)
			require.Len(t, summaries, 1)
			require.True(t, summaries[0].Retired)
			require.True(t, summaries[0].SchedulePausePending)
			require.NoError(t, b.CompleteSchedulePauses(t.Context(), d.ID))
			after, err := b.Retirements(t.Context())
			require.NoError(t, err)
			require.Equal(t, before[d.ID], after[d.ID])
			publishes, err := b.ListPublishes(d.ID)
			require.NoError(t, err)
			require.Len(t, publishes, 2)
			for i, c := range publishes {
				require.Equal(t, 2-i, *c.PublishedVersion)
				require.Nil(t, c.Body)
			}
			draft := d
			draft.ID = "unpublished"
			draft.Version = 0
			_, err = b.SaveDraft(draft)
			require.NoError(t, err)
			require.NoError(t, b.RetirePublished(t.Context(), draft.ID, 0))
			_, err = b.Publish(draft.ID)
			require.ErrorIs(t, err, ErrRetired)
			require.ErrorIs(t, b.DeleteDraft(t.Context(), draft.ID), ErrRetired)
			after, err = b.Retirements(t.Context())
			require.NoError(t, err)
			require.Contains(t, after, draft.ID)
			checkRetirementParents(t, b)
		})
	}
}

func TestRetirementReservesReferenceScan(t *testing.T) {
	b, err := New(t.TempDir())
	require.NoError(t, err)
	defer func() { require.NoError(t, b.Close(t.Context())) }()
	ctx := t.Context()
	finish, err := b.BeginDefinitionWrite(ctx, "parent", "me", "")
	require.NoError(t, err)
	_, err = b.BeginRetirement(ctx, "child", "me", "")
	require.ErrorIs(t, err, ErrConfigurationBusy)
	require.NoError(t, finish())
	end, err := b.BeginRetirement(ctx, "child", "me", "")
	require.NoError(t, err)
	_, err = b.BeginDefinitionWrite(ctx, "parent", "me", "")
	require.ErrorIs(t, err, ErrConfigurationBusy)
	require.NoError(t, end())
	finish, err = b.BeginDefinitionWrite(ctx, "parent", "me", "")
	require.NoError(t, err)
	require.NoError(t, finish())
}

func checkRetirementParents(t *testing.T, b Backend) {
	t.Helper()
	ctx := t.Context()
	end := []model.Step{{ID: "end", Type: "end"}}
	child := model.Definition{
		ID:            "shared",
		Name:          "Shared",
		Kind:          "child",
		SchemaVersion: "1.0",
		Steps:         end,
	}
	_, err := b.SaveDraft(child)
	require.NoError(t, err)
	_, err = b.Publish(child.ID)
	require.NoError(t, err)
	ref := model.Step{ID: "invoke", Type: "subworkflow", DefinitionID: child.ID, Version: 1}
	parent := model.Definition{
		ID:            "billing",
		Name:          "Billing",
		SchemaVersion: "1.0",
		Steps:         []model.Step{ref},
	}
	_, err = b.SaveDraft(parent)
	require.NoError(t, err)
	_, err = b.Publish(parent.ID)
	require.NoError(t, err)
	parent.Steps = end
	_, err = b.SaveDraft(parent)
	require.NoError(t, err)
	_, err = b.Publish(parent.ID)
	require.NoError(t, err)
	other := model.Definition{
		ID:            "invoices",
		Name:          "Invoices",
		SchemaVersion: "1.0",
		Steps:         end,
		SignalHandlers: []model.SignalHandler{
			{ID: "signal", SignalName: "received", Steps: []model.Step{ref}},
		},
	}
	_, err = b.SaveDraft(other)
	require.NoError(t, err)
	var blocked *ParentReferences
	require.ErrorAs(t, b.RetirePublished(ctx, child.ID, 1), &blocked)
	require.Equal(
		t,
		[]ParentReference{
			{ID: parent.ID, Name: parent.Name, Version: 1},
			{ID: other.ID, Name: other.Name},
		},
		blocked.Parents,
	)
	require.NoError(t, b.RetirePublished(ctx, parent.ID, 2))
	active, err := b.Retirements(ctx)
	require.NoError(t, err)
	require.NotContains(t, active, child.ID)
	require.ErrorAs(t, b.RetirePublished(ctx, child.ID, 1), &blocked)
	require.Len(t, blocked.Parents, 1)
	other.SignalHandlers = nil
	_, err = b.SaveDraft(other)
	require.NoError(t, err)
	require.NoError(t, b.RetirePublished(ctx, child.ID, 1))
}
