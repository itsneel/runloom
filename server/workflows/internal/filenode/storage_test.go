package filenode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScopedFileOperations(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "team", "docs", "invoices")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c := Connection{
		ID:        "archive",
		Provider:  "nfs",
		Container: "docs",
		Prefix:    "invoices",
		Writable:  true,
	}
	call := func(action, path, content string) (Result, error) {
		return Execute(
			context.Background(),
			c,
			"team",
			"",
			root,
			Operation{
				ConnectionID:      c.ID,
				Action:            action,
				Path:              path,
				Content:           content,
				AllowedExtensions: []string{".txt"},
			},
			DefaultMaxBytes,
		)
	}
	empty, err := call("list", ".", "")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(empty)
	if err != nil || !strings.Contains(string(encoded), `"entries":[]`) {
		t.Fatalf("empty list response: %s (%v)", encoded, err)
	}
	if _, err := call("write", "order.txt", "b3JkZXI="); err != nil {
		t.Fatal(err)
	}
	got, err := call("read", "order.txt", "")
	if err != nil || got.Content == nil || *got.Content != "b3JkZXI=" {
		t.Fatal(got, err)
	}
	got, err = call("list", ".", "")
	if err != nil || len(got.Entries) != 1 {
		t.Fatal(got, err)
	}
	if err := os.Symlink(root, filepath.Join(dir, "outside")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"../order.txt",
		"/absolute",
		"outside/team/docs/invoices/order.txt",
	} {
		if _, err := call("read", p, ""); err == nil {
			t.Fatal("accepted path", p)
		}
	}
	c.Writable = false
	if _, err := call("delete", "order.txt", ""); err == nil {
		t.Fatal("deleted read-only file")
	}
	c.Writable = true
	if _, err := call("delete", "order.txt", ""); err != nil {
		t.Fatal(err)
	}
}

func TestRunFolderBoundary(t *testing.T) {
	const run = "38b4e54d-3522-4d15-8a72-8b1fb5cbc386"
	root := t.TempDir()
	connection := Connection{ID: "reports", Provider: "nfs", Container: "share", Writable: true}
	dir := filepath.Join(root, "team", "share")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	scoped, err := connection.ForRun(run)
	if err != nil || scoped.Prefix != run {
		t.Fatal(scoped, err)
	}
	if _, err = connection.ForRun("../other"); err == nil {
		t.Fatal("accepted invalid run ID")
	}
	op := Operation{
		ConnectionID:      "reports",
		Action:            "list",
		Path:              ".",
		AllowedExtensions: []string{".csv"},
	}
	result, err := Execute(context.Background(), scoped, "team", "", root, op, 100)
	if err != nil || len(result.Entries) != 0 {
		t.Fatal(result, err)
	}
	if err = os.Mkdir(filepath.Join(dir, "another-run"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("another-run", filepath.Join(dir, run)); err != nil {
		t.Fatal(err)
	}
	op.Action, op.Path, op.Content = "write", "out/report.csv", "b2s="
	if _, err = Execute(context.Background(), scoped, "team", "", root, op, 100); err == nil {
		t.Fatal("accepted a symlink as the run folder")
	}
}

func TestStagedReviewFileRespectsConnectionAndLimit(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "team", "volume"), 0o700))
	c := Connection{ID: "receipts", Provider: "nfs", Container: "volume", Writable: true}
	c, err := c.ForRun("728f0de8-394c-4d7d-b602-56fc4b8df5a4")
	require.NoError(t, err)
	payload := strings.Repeat("a", InlineBytes+1)
	source, err := os.CreateTemp(t.TempDir(), "receipt")
	require.NoError(t, err)
	defer source.Close()
	_, err = source.WriteString(payload)
	require.NoError(t, err)
	op := Operation{
		Action:            "write",
		ConnectionID:      c.ID,
		Path:              "receipts/attachment.csv",
		AllowedExtensions: []string{".csv"},
	}
	require.ErrorIs(
		t,
		Upload(t.Context(), c, "team", "", root, op, InlineBytes, source),
		ErrFileSize,
	)
	require.NoError(t, Upload(t.Context(), c, "team", "", root, op, int64(len(payload)), source))
	got, err := os.ReadFile(filepath.Join(root, "team", "volume", c.Prefix, op.Path))
	require.NoError(t, err)
	require.Equal(t, payload, string(got))
	c.Writable = false
	require.Error(t, Upload(t.Context(), c, "team", "", root, op, int64(len(payload)), source))
}
