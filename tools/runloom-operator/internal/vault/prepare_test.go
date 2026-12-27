package vault

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPrepare(t *testing.T) {
	d := t.TempDir()
	old := filepath.Join(d, "old")
	if err := os.WriteFile(old, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(d, name)) // #nosec G304 -- private test directory
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	args := []string{"--vault", old, "--out", filepath.Join(d, "new"), "--derived"}
	if Run(args[:4]) == nil {
		t.Fatal("missing explicit current keyring")
	}
	if err := Run(args); err != nil {
		t.Fatal(err)
	}
	if Run(args) == nil {
		t.Fatal("overwrote key material")
	}
	if b := read("new/encryption-key"); len(b) != 32 || bytes.Equal(b, make([]byte, 32)) {
		t.Fatal("bad new key")
	}
	var a, b ring
	if json.Unmarshal(read("new/stage.json"), &a) != nil ||
		json.Unmarshal(read("new/active.json"), &b) != nil {
		t.Fatal("invalid ring")
	}
	if a.Active != "vault-derived-v1" || len(a.Keys) != 2 || b.Active == a.Active ||
		!bytes.Equal(a.Keys[b.Active], b.Keys[b.Active]) || len(a.Keys[a.Active]) != 32 {
		t.Fatal("bad cutover")
	}
	if err := Run([]string{
		"--vault", old, "--out", filepath.Join(d, "next"),
		"--keyring", filepath.Join(d, "new/active.json"),
	}); err != nil {
		t.Fatal(err)
	}
	var c ring
	if json.Unmarshal(read("next/stage.json"), &c) != nil || c.Active != b.Active ||
		len(c.Keys) != 3 {
		t.Fatal("previous keys lost")
	}
}
