// Package vault prepares key material and migrates offline Workflows databases.
package vault

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

const derivedID = "vault-derived-v1"

type ring struct {
	Active string            `json:"active"`
	Keys   map[string][]byte `json:"keys"`
}

// Run creates a private, never-overwritten set of paired rollout files.
func Run(args []string) error {
	fs := flag.NewFlagSet("vault prepare", flag.ContinueOnError)
	file := fs.String("vault", "", "current raw 32-byte vault key file")
	existing := fs.String("keyring", "", "current execution keyring file")
	derived := fs.Bool("derived", false, "confirm execution keys are derived from the vault")
	out := fs.String("out", "", "new private output directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *out == "" || *file == "" || *derived == (*existing != "") {
		return errors.New("require --vault, --out and exactly one of --derived or --keyring")
	}
	old, err := os.ReadFile(*file)
	if err != nil || len(old) != 32 {
		return errors.New("expected current raw 32-byte key")
	}
	defer clear(old)
	var raw []byte
	if *existing != "" {
		raw, err = os.ReadFile(*existing)
		if err != nil {
			return errors.New("unable to read existing keyring")
		}
		defer clear(raw)
	}
	files, err := Prepare(old, raw)
	if err != nil {
		return err
	}
	if err = os.Mkdir(*out, 0o700); err != nil {
		return fmt.Errorf("create new directory: %w", err)
	}
	for name, data := range files {
		if err = os.WriteFile(filepath.Join(*out, name), data, 0o600); err != nil {
			return errors.New("incomplete output, discard directory and retry before rollout")
		}
	}
	return nil
}

// Prepare returns the paired rollout data in memory. Only nil selects vault derivation.
func Prepare(old, existing []byte) (map[string][]byte, error) {
	if len(old) != 32 {
		return nil, errors.New("expected current raw 32-byte key")
	}
	vault := make([]byte, 32)
	if _, err := rand.Read(vault); err != nil {
		return nil, err
	}
	return prepareWithKey(old, existing, vault)
}

func prepareWithKey(old, existing, vault []byte) (map[string][]byte, error) {
	r, err := load(old, existing)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, 32)
	if _, err = rand.Read(payload); err != nil {
		return nil, err
	}

	defer clear(payload)
	name := "execution-" + rand.Text()
	if _, exists := r.Keys[name]; exists {
		return nil, errors.New("duplicate key ID")
	}
	r.Keys[name] = payload
	stage, err := json.Marshal(r)
	if err != nil || len(stage) > 65536 {
		return nil, errors.New("staged keyring too large")
	}
	r.Active = name
	active, err := json.Marshal(r)
	if err != nil || len(active) > 65536 {
		return nil, errors.New("active keyring too large")
	}
	return map[string][]byte{
		"encryption-key": vault, "stage.json": stage, "active.json": active,
	}, nil
}

func load(old, b []byte) (ring, error) {
	if b == nil {
		mac := hmac.New(sha256.New, old)
		mac.Write([]byte("runloom/execution-encryption/v1"))
		return ring{derivedID, map[string][]byte{derivedID: mac.Sum(nil)}}, nil
	}
	var r ring

	if len(b) > 65536 || json.Unmarshal(b, &r) != nil || len(r.Keys[r.Active]) != 32 {
		return ring{}, errors.New("invalid existing execution keyring")
	}
	for name, key := range r.Keys {
		if name == "" || len(name) > 128 || len(key) != 32 {
			return ring{}, errors.New("invalid retained key")
		}
	}
	return r, nil
}
