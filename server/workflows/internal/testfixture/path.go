// Package testfixture locates shared inputs for Workflows tests.
package testfixture

import (
	"os"
	"path/filepath"
	"testing"
)

// Path resolves a name relative to common/ in both the repository and the
// isolated export. Go runs each test from its own package directory.
func Path(t testing.TB, name string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "..", "..", "common", name)
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("cannot locate Workflows module for fixture %q", name)
		}
		dir = parent
	}
}
