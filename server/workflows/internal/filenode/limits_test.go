package filenode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeploymentFileLimit(t *testing.T) {
	for input, want := range map[string]int64{"": 100_000_000, "1": 1_000_000, "250": 250_000_000} {
		got, err := DeploymentLimit(input)
		if err != nil || got != want {
			t.Fatalf("%q: %d, %v", input, got, err)
		}
	}
	for _, input := range []string{"0", "-1", "abc", "9223372036855"} {
		if _, err := DeploymentLimit(input); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
}

func TestFileSizeBoundariesAndAtomicCopy(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "team", "docs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c := Connection{ID: "docs", Provider: "nfs", Container: "docs", Writable: true}
	run := func(op Operation, cap int64) (Result, error) {
		op.ConnectionID = c.ID
		return Execute(context.Background(), c, "team", "", root, op, cap)
	}
	file := filepath.Join(dir, "input.csv")
	if err := os.WriteFile(file, []byte("input"), 0o600); err != nil {
		t.Fatal(err)
	}
	read := Operation{Action: "read", Path: "input.csv", AllowedExtensions: []string{".csv"}}
	for _, size := range []int64{InlineBytes, InlineBytes + 1, DefaultMaxBytes} {
		if err := os.Truncate(file, size); err != nil {
			t.Fatal(err)
		}
		got, err := run(read, DefaultMaxBytes)
		if err != nil {
			t.Fatal(err)
		}
		if size == InlineBytes {
			if got.Content == nil {
				t.Fatal("missing inline content")
			}
		} else {
			encoded, err := json.Marshal(got)
			if err != nil || len(encoded) > 200 || got.Content != nil || got.ConnectionID != c.ID ||
				got.SizeBytes != size {
				t.Fatal("expected only a storage reference", err)
			}
		}
	}
	copyOp := Operation{
		Action:            "write",
		Path:              "result.csv",
		SourcePath:        "input.csv",
		AllowedExtensions: []string{".CSV"},
	}
	if _, err := run(copyOp, DefaultMaxBytes); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, copyOp.Path)
	info, err := os.Stat(dest)
	if err != nil || info.Size() != DefaultMaxBytes {
		t.Fatal("large copy incomplete", err)
	}
	if err = os.WriteFile(dest, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.Truncate(file, DefaultMaxBytes+1); err != nil {
		t.Fatal(err)
	}
	nodeLimit := DefaultMaxBytes * 2
	copyOp.MaxSizeBytes = &nodeLimit
	if _, err = run(copyOp, DefaultMaxBytes); !errors.Is(err, ErrFileSize) {
		t.Fatal("node exceeded Helm cap", err)
	}
	if got, err := run(read, DefaultMaxBytes*2); err != nil || got.SizeBytes != DefaultMaxBytes+1 {
		t.Fatal("operator override should permit larger files", err)
	}
	nodeLimit = 3
	if _, err = run(copyOp, DefaultMaxBytes*2); !errors.Is(err, ErrFileSize) {
		t.Fatal("node limit ignored", err)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != "original" {
		t.Fatal("destination changed", err)
	}
	if _, err = run(
		Operation{
			Action:            "write",
			Path:              "result.csv",
			Content:           "YWJjZA==",
			MaxSizeBytes:      &nodeLimit,
			AllowedExtensions: []string{".csv"},
		},
		DefaultMaxBytes,
	); !errors.Is(
		err,
		ErrFileSize,
	) {
		t.Fatal(err)
	}
}

func TestStreamRejectsOversizeBeforeDestinationWrite(t *testing.T) {
	for _, action := range []string{"read", "write"} {
		op := Operation{Action: action, Path: "dest.csv"}
		if action == "write" {
			op.SourcePath = "src.csv"
		}
		_, err := transfer(
			context.Background(),
			op,
			InlineBytes+5,
			func(string) (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader(strings.Repeat("a", InlineBytes+6))), nil
			},
			func(io.ReadSeeker) error { t.Fatal("published oversized stream"); return nil },
		)
		if !errors.Is(err, ErrFileSize) {
			t.Fatal(action, err)
		}
	}
}

func TestFileOperationsRequireExtensions(t *testing.T) {
	for _, action := range []string{"list", "read", "write", "delete"} {
		for _, extensions := range [][]string{nil, {}, {""}, {" "}, {"*"}} {
			op := Operation{
				ConnectionID:      "docs",
				Action:            action,
				Path:              "report.csv",
				AllowedExtensions: extensions,
			}
			for _, resolved := range []bool{false, true} {
				if op.Validate(resolved) == nil {
					t.Errorf("%s accepted %q (resolved=%v)", action, extensions, resolved)
				}
			}
		}
	}
}

func TestFileExtensionRules(t *testing.T) {
	op := Operation{
		ConnectionID:      "docs",
		Path:              "reports/old.Tar.GZ",
		AllowedExtensions: []string{".csv", ".tar.gz"},
	}
	for _, action := range []string{"read", "write", "delete"} {
		op.Action = action
		op.Path = "reports/old.Tar.GZ"
		if err := op.Validate(true); err != nil {
			t.Fatal(err)
		}
		op.Path = "reports/old.Tar.GZ.exe"
		if err := op.Validate(true); err == nil {
			t.Fatal(action, "accepted disallowed suffix")
		}
		op.Path = "${input.name}"
		if err := op.Validate(false); err != nil {
			t.Fatal(err)
		}
	}
	op.Action = "write"
	op.Path = "ok.csv"
	op.SourcePath = "not-allowed.txt"
	if err := op.Validate(true); err == nil {
		t.Fatal("allowed source with disallowed extension")
	}
	op.SourcePath = ""
	op.AllowedExtensions = []string{"*"}
	if err := op.Validate(true); err == nil {
		t.Fatal("accepted wildcard")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "team", "docs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "A.CSV", "a.csv.bak"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	op.Action = "list"
	op.AllowedExtensions = []string{".csv"}
	op.Path = "."
	got, err := Execute(
		context.Background(),
		Connection{ID: "docs", Provider: "nfs", Container: "docs"},
		"team",
		"",
		root,
		op,
		DefaultMaxBytes,
	)
	if err != nil || len(got.Entries) != 1 || got.Entries[0] != "A.CSV" {
		t.Fatal(got, err)
	}
}
