package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/itsneel/runloom/workflows/internal/model"
)

func TestNodeAttribution(t *testing.T) {
	for _, db := range []struct{ driver, env string }{
		{"file", ""},
		{"postgres", "RUNLOOM_TEST_POSTGRES_URL"},
		{"mongodb", "RUNLOOM_TEST_MONGODB_URL"},
	} {
		t.Run(db.driver, func(t *testing.T) {
			ctx := context.Background()
			url := os.Getenv(db.env)
			if db.env != "" && url == "" {
				t.Skip("disposable database not configured")
			}
			s, err := OpenTeam(
				ctx,
				db.driver,
				url,
				"runloom_project_reopen_test",
				t.TempDir(),
				uuid.NewString(),
			)
			require.NoError(t, err)
			defer s.Close(ctx)
			d := model.Definition{
				ID:            "test",
				Name:          "Attribution",
				SchemaVersion: "1.0",
				Steps: []model.Step{
					{ID: "one", Name: "One", Type: "activity", Activity: "runloom.echo"},
				},
			}
			write := func(m CommitMeta) { _, _, e := s.CommitDraft(d, m); require.NoError(t, e) }
			history := func(v int) NodeHistory {
				a, e := s.NodeHistory(ctx, d.ID, v)
				require.NoError(t, e)
				return a
			}
			write(CommitMeta{Actor: "creator", ActorName: "Creator", Source: "import"})
			first := history(0)["one"]
			require.Equal(t, "Creator", first.Created.Name)
			require.Equal(t, "import", first.Created.Source)
			require.NotEmpty(t, first.Created.At)
			require.Nil(t, first.Updated)
			_, err = s.Publish(d.ID)
			require.NoError(t, err)
			d.Name = "Other workflow name"
			d.Layout = &model.CanvasLayout{
				Positions: map[string]model.CanvasPoint{"one": {X: 100, Y: 50}},
			}
			write(CommitMeta{Actor: "layout-editor"})
			require.Equal(t, first, history(0)["one"])
			d.Steps[0].Name = "Changed"
			write(CommitMeta{Actor: "editor", ActorName: "Editor", Source: "lumi"})
			current := history(0)["one"]
			require.Equal(t, first.Created, current.Created)
			require.Equal(t, "lumi", current.Updated.Source)
			require.Equal(t, "Editor", current.Updated.Name)
			require.NotEmpty(t, current.Updated.At)
			require.Equal(t, first, history(1)["one"])
			d.Steps[0].ID = "renamed"
			write(CommitMeta{Actor: "editor2", Renames: map[string]string{"renamed": "one"}})
			rec := history(0)["renamed"]
			require.Equal(t, first.Created, rec.Created)
			require.Equal(t, "editor2", rec.Updated.Actor)
			d.Steps = nil
			write(CommitMeta{Actor: "remove"})
			d.Steps = []model.Step{
				{ID: "one", Name: "New", Type: "activity", Activity: "runloom.echo"},
			}
			write(CommitMeta{Actor: "another"})
			rec = history(0)["one"]
			require.Equal(t, "another", rec.Created.Actor)
			require.Nil(t, rec.Updated)
		})
	}
}

func TestNestedNodeAttribution(t *testing.T) {
	d := model.Definition{
		Steps: []model.Step{
			{
				ID:   "fork",
				Type: "parallel",
				Branches: []model.Branch{
					{ID: "path", Steps: []model.Step{{ID: "nested", Name: "One"}}},
				},
			},
		},
		SignalHandlers: []model.SignalHandler{
			{ID: "cancel", SignalName: "cancel", Steps: []model.Step{{ID: "process"}}},
		},
	}
	a := nextNodeHistory(nil, d, NodeStamp{Actor: "first"}, false, nil)
	d.Steps[0].Branches[0].Steps[0].Name = "Two"
	d.SignalHandlers[0].Steps[0].Name = "Edited"
	b := nextNodeHistory(a, d, NodeStamp{Actor: "second"}, false, nil)
	require.Equal(t, a["fork"], b["fork"])
	require.Equal(t, a["@handler:cancel"], b["@handler:cancel"])
	require.Equal(t, "second", b["nested"].Updated.Actor)
	require.Equal(t, "second", b["process"].Updated.Actor)
}

func TestLegacyNodeAttribution(t *testing.T) {
	s, err := New(t.TempDir())
	require.NoError(t, err)
	d := model.Definition{
		SchemaVersion: "1.0",
		ID:            "example",
		Name:          "A",
		Steps:         []model.Step{{ID: "sample", Type: "wait", Seconds: 3}},
	}
	_, commit, err := s.CommitDraft(d, CommitMeta{Actor: "historical"})
	require.NoError(t, err)
	entries, err := os.ReadDir(s.commitDir(d.ID))
	require.NoError(t, err)
	commit.NodeHistory = nil
	require.NoError(t, s.writeJSON(filepath.Join(s.commitDir(d.ID), entries[0].Name()), commit))
	d.Steps[0].Seconds++
	_, _, err = s.CommitDraft(d, CommitMeta{Actor: "today"})
	require.NoError(t, err)
	nodes, err := s.NodeHistory(t.Context(), d.ID, 0)
	require.NoError(t, err)
	require.True(t, nodes["sample"].FirstSeen)
	require.Equal(t, "historical", nodes["sample"].Created.Actor)
	require.Equal(t, "today", nodes["sample"].Updated.Actor)
}
