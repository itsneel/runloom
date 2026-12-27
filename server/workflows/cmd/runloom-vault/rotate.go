package main

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/itsneel/runloom/workflows/internal/recordset"
)

var errRecord = errors.New("invalid encrypted record or incorrect key")

type bucket struct {
	repo       recordset.Repository
	team, kind string
}

type (
	visitor  func(bucket) error
	rotation struct {
		old, next cipher.AEAD
		scan      func(context.Context, visitor) error
	}
)
type counts struct{ Total, Pending int }

func (r rotation) run(ctx context.Context, mode string) (counts, error) {
	before, err := r.pass(ctx, false)
	if err != nil {
		return before, err
	}
	if before.Total == 0 {
		return before, errors.New("empty vault, check the selected database")
	}
	switch mode {
	case "check":
		return before, nil
	case "verify":
		if before.Pending != 0 {
			return before, errors.New("incomplete migration")
		}
		return before, nil
	case "apply":
		if _, err = r.pass(ctx, true); err != nil {
			return before, err
		}
		after, err := r.pass(ctx, false)
		if err == nil && (after.Pending != 0 || after.Total != before.Total) {
			err = errors.New("verification failed, keep writers offline")
		}
		return after, err
	default:
		return before, errors.New("unknown mode")
	}
}

func (r rotation) pass(ctx context.Context, write bool) (counts, error) {
	var n counts
	err := r.scan(ctx, func(b bucket) error {
		records, rev, err := b.repo.Read(ctx)
		if err != nil {
			return errors.New("read failed")
		}
		start := n.Pending
		for key, raw := range records {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := r.process(b, key, raw, records, &n, write); err != nil {
				return err
			}
		}
		if write && n.Pending != start {
			ok, err := b.repo.Swap(ctx, rev, records)
			if err != nil || !ok {
				return errors.New("storage error or revision conflict, check before retrying")
			}
		}
		return nil
	})
	return n, err
}

// Preserve unknown fields and identifiers. Bind each value to its original application
// context, including legacy secret origins and the full delivery replay identifier.
func (r rotation) process(
	b bucket,
	key string,
	raw json.RawMessage,
	records recordset.Records,
	n *counts,
	write bool,
) error {
	var fields map[string]json.RawMessage
	if b.kind == "secrets" && !strings.HasPrefix(key, "secrets/map/") &&
		!strings.HasPrefix(key, "connections/map/") {
		return nil
	}
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return errRecord
	}
	get := func(name string) string {
		var s string
		if json.Unmarshal(fields[name], &s) != nil {
			return ""
		}
		return s
	}
	start := n.Pending
	change := func(name, aad string, optional bool) error {
		if optional && (fields[name] == nil || string(fields[name]) == `""`) {
			return nil
		}
		value, changed, err := r.convert(get(name), []byte(aad), write)
		if err != nil {
			return err
		}
		n.Total++
		if changed {
			n.Pending++
			if write {
				encoded, err := json.Marshal(value)
				if err != nil {
					return err
				}
				fields[name] = encoded
			}
		}
		return nil
	}
	var err error
	if b.kind == "secrets" {
		parts := strings.SplitN(key, "/", 3)
		id := parts[2]
		if get("team_id") == "" || !strings.HasPrefix(id, get("team_id")+"/") {
			return errRecord
		}
		if parts[0] == "secrets" {
			err = change("ciphertext", id+"\x00"+get("origin"), false)
		} else {
			err = change("ciphertext", "database:"+id, false)
			if err == nil {
				err = change("oauth_session", "oauth:"+id, true)
			}
		}
	} else {
		if key == "" || get("id") != key {
			return errRecord
		}
		aad := "webhook\x00" + b.team + "\x00" + key
		if b.kind == "targets" {
			err = change("key", aad, true)
			if err == nil {
				err = change("previous", aad, true)
			}
		} else {
			err = change("sealed", aad, true)
		}
	}
	if err == nil && write && start != n.Pending {
		records[key], err = json.Marshal(fields)
	}
	return err
}

func seal(a cipher.AEAD, aad, plain []byte) string {
	nonce := make([]byte, a.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(a.Seal(nonce, nonce, plain, aad))
}

func decrypt(a cipher.AEAD, encoded string, aad []byte) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(encoded)
	n := a.NonceSize()
	if err != nil || len(b) < n {
		return nil, errRecord
	}
	return a.Open(nil, b[:n], b[n:], aad)
}

func (r rotation) convert(s string, aad []byte, write bool) (string, bool, error) {
	// Already migrated scopes are safe to revisit after interruption.
	if plain, err := decrypt(r.next, s, aad); err == nil {
		clear(plain)
		return s, false, nil
	}
	plain, err := decrypt(r.old, s, aad)
	if err != nil {
		return "", false, errRecord
	}
	defer clear(plain)
	if !write {
		return s, true, nil
	}
	out := seal(r.next, aad, plain)
	check, err := decrypt(r.next, out, aad)
	defer clear(check)
	if err != nil || !bytes.Equal(plain, check) {
		return "", false, errRecord
	}
	return out, true, nil
}
