package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/itsneel/runloom/workflows/internal/activities"
	"github.com/itsneel/runloom/workflows/internal/engine"
	"github.com/itsneel/runloom/workflows/internal/filenode"
	"github.com/itsneel/runloom/workflows/internal/model"
	"github.com/itsneel/runloom/workflows/internal/store"
)

func downloadArchive(t *testing.T, f *consumerFixture, id string) map[string]string {
	t.Helper()
	req := httptest.NewRequest("GET", "/api/v1/studio/runs/"+id+"/files.zip", nil)
	req.Header.Set("Authorization", "Bearer admin")
	req.Header.Set("X-Runloom-Team", f.team)
	res := httptest.NewRecorder()
	f.g.ServeHTTP(res, req)
	require.Equal(t, 200, res.Code, res.Body.String())
	require.Equal(t, "application/zip", res.Header().Get("Content-Type"))
	reader, err := zip.NewReader(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len()))
	require.NoError(t, err)
	items := map[string]string{}
	for _, entry := range reader.File {
		r, err := entry.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(r)
		r.Close()
		require.NoError(t, err)
		items[entry.Name] = string(data)
	}
	return items
}

func TestRunFilesLive(t *testing.T) {
	address := os.Getenv("RUNLOOM_REVIEW_TEST_TEMPORAL")
	if address == "" {
		t.Skip("requires disposable Temporal server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	c, err := client.Dial(client.Options{HostPort: address})
	require.NoError(t, err)
	defer c.Close()
	queue := "run-files-" + uuid.NewString()
	f := newConsumerFixtureClient(t, c, queue)
	tenant, err := f.g.tenant(ctx, f.team)
	require.NoError(t, err)
	root := t.TempDir()
	tenant.server.fileStorage.root = root
	require.NoError(t, os.MkdirAll(filepath.Join(root, f.team, "volume"), 0o700))
	url := "/api/v1/studio/orgs/" + f.org + "/teams/" + f.team + "/storage-connections/reports"
	connection := map[string]any{
		"name":      "Reports",
		"provider":  "nfs",
		"container": "volume",
		"prefix":    "/orders",
		"writable":  true,
	}
	res := f.call("PUT", url, "admin", "", connection)
	require.Equal(t, 200, res.Code, res.Body.String())
	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflow(engine.RunloomWorkflow)
	files := &activities.Files{
		MountRoot: root,
		Directory: f.directory.Repo,
		MaxBytes:  filenode.DefaultMaxBytes,
	}
	w.RegisterActivityWithOptions(
		files.Execute,
		activity.RegisterOptions{Name: "runloom.internal.file"},
	)
	require.NoError(t, w.Start())
	defer w.Stop()
	var firstID, firstRun, firstPath string
	for _, value := range []string{"first", "second"} {
		id := f.team + "-" + uuid.NewString()
		path := "out/report.txt"
		write := filenode.Operation{
			ConnectionID:      "reports",
			Action:            "write",
			Path:              path,
			Content:           base64.StdEncoding.EncodeToString([]byte(value)),
			AllowedExtensions: []string{".txt"},
		}
		read := write
		read.Action = "read"
		read.Content = ""
		d := model.Definition{
			SchemaVersion: "1.0",
			ID:            "write-read",
			Name:          "Write and read",
			Version:       1,
			Steps: []model.Step{
				{ID: "save", Type: "file", File: &write},
				{ID: "load", Type: "file", File: &read},
			},
		}
		run, err := c.ExecuteWorkflow(
			ctx,
			client.StartWorkflowOptions{ID: id, TaskQueue: queue},
			engine.RunloomWorkflow,
			model.RunInput{TeamID: f.team, Definition: d},
		)
		require.NoError(t, err)
		_, err = tenant.backend.RecordRunStart(
			store.RunRecord{
				WorkflowID:     id,
				TemporalRunID:  run.GetRunID(),
				TemporalStatus: "running",
			},
		)
		require.NoError(t, err)
		var out model.RunResult
		require.NoError(t, run.Get(ctx, &out))
		require.Equal(t, write.Content, out.Steps["load"].Output.(map[string]any)["content_base64"])
		// Exercise the same live-state refresh as opening a run in Studio.
		req := httptest.NewRequest("GET", "/api/v1/studio/runs/"+id, nil)
		req.Header.Set("Authorization", "Bearer admin")
		req.Header.Set("X-Runloom-Team", f.team)
		res := httptest.NewRecorder()
		f.g.ServeHTTP(res, req)
		require.Equal(t, 200, res.Code, res.Body.String())
		storedPath := out.Steps["save"].Output.(map[string]any)["path"].(string)
		require.Regexp(t, "^out/[0-9a-f-]{36}\\.txt$", storedPath)
		require.Equal(
			t,
			map[string]string{"storage/reports/" + storedPath: value},
			downloadArchive(t, f, id),
		)
		if firstID == "" {
			firstID, firstRun, firstPath = id, run.GetRunID(), storedPath
		}
	}
	p := filepath.Join(root, f.team, "volume", "orders", firstRun, firstPath)
	require.NoError(t, os.WriteFile(p, []byte("updated"), 0o600))
	require.Equal(t, "updated", downloadArchive(t, f, firstID)["storage/reports/"+firstPath])
	// An upload remains independently downloadable when a storage object disappears.
	tenant.server.reviewUploadsRoot = t.TempDir()
	reviewRoot := tenant.server.reviewMount(f.team)
	require.NoError(t, os.MkdirAll(filepath.Join(reviewRoot, firstRun), 0o700))
	uploaded, err := storeReviewUpload(
		reviewRoot,
		firstRun+"/review-test",
		"invoice.csv",
		".csv",
		20,
		bytes.NewBufferString("invoice"),
	)
	require.NoError(t, err)
	require.NoError(t, os.Remove(p))
	remaining := downloadArchive(t, f, firstID)
	require.Equal(t, "invoice", remaining["review/"+filepath.Base(uploaded.Path)])
	require.Contains(t, remaining["unavailable-files.json"], "storage/reports/"+firstPath)
	require.Len(t, remaining, 2)
}
