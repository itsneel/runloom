package filenode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopedFileOperations(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "team", "docs", "invoices")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	c := Connection{ID: "archive", Provider: "nfs", Container: "docs", Prefix: "invoices", Writable: true}
	call := func(action, path, content string) (Result, error) {
		return Execute(context.Background(), c, "team", "", root, Operation{ConnectionID: c.ID, Action: action, Path: path, Content: content, AllowedExtensions: []string{".txt"}}, DefaultMaxBytes)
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
	for _, p := range []string{"../order.txt", "/absolute", "outside/team/docs/invoices/order.txt"} {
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
