package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"

	vaultsdk "github.com/itsneel/runloom/sdk/go-vault"
	"github.com/itsneel/runloom/sdk/go-vault/recordset"
)

type memory struct {
	data     recordset.Records
	rev      int64
	conflict bool
}

func (m *memory) Read(context.Context) (recordset.Records, int64, error) {
	r := recordset.Records{}
	for k, v := range m.data {
		r[k] = v
	}
	return r, m.rev, nil
}

func (m *memory) Swap(_ context.Context, v int64, r recordset.Records) (bool, error) {
	if m.conflict || v != m.rev {
		return false, nil
	}
	m.data = r
	m.rev++
	return true, nil
}

func TestRotate(t *testing.T) {
	makeKey := func() cipher.AEAD {
		b, err := aes.NewCipher(randBytes(t))
		if err != nil {
			t.Fatal(err)
		}
		a, err := cipher.NewGCM(b)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	old, next := makeKey(), makeKey()
	enc := func(aad string) string { return vaultsdk.Seal(old, []byte(aad), []byte("sample")) }
	raw := func(v map[string]string) json.RawMessage {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	seeds := &memory{data: recordset.Records{
		"secrets/map/t/s": raw(
			map[string]string{
				"ciphertext": enc("t/s\x00legacy"),
				"origin":     "legacy",
				"team_id":    "t",
				"name":       "s",
			},
		),
		"connections/map/t/c": raw(
			map[string]string{
				"ciphertext":    enc("database:t/c"),
				"oauth_session": enc("oauth:t/c"),
				"team_id":       "t",
			},
		),
	}}
	hook := &memory{
		data: recordset.Records{
			"a": raw(
				map[string]string{
					"id":       "a",
					"key":      enc("webhook\x00t\x00a"),
					"previous": enc("webhook\x00t\x00a"),
				},
			),
		},
	}
	deliveries := &memory{
		data: recordset.Records{"x": raw(map[string]string{"id": "x", "sealed": "bad"})},
	}
	scan := func(_ context.Context, visit visitor) error {
		for _, it := range []bucket{
			{seeds, "", "secrets"}, {hook, "t", "targets"}, {deliveries, "t", "deliveries"},
		} {
			if err := visit(it); err != nil {
				return err
			}
		}
		return nil
	}
	ctx := t.Context()
	r := rotation{old, next, scan}
	if _, err := r.run(ctx, "apply"); err == nil || seeds.rev != 0 {
		t.Fatal("invalid preflight")
	}
	deliveries.data["x"] = raw(map[string]string{"id": "x", "sealed": enc("webhook\x00t\x00x")})
	if n, err := r.run(ctx, "check"); err != nil || n.Total != 6 || seeds.rev != 0 {
		t.Fatal(n, err)
	}
	hook.conflict = true
	if _, err := r.run(ctx, "apply"); err == nil || seeds.rev != 1 {
		t.Fatal("conflict")
	}
	hook.conflict = false
	if _, err := r.run(ctx, "verify"); err == nil {
		t.Fatal("partial cutover")
	}
	if _, err := r.run(ctx, "apply"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(ctx, "apply"); err != nil || seeds.rev != 1 {
		t.Fatal("not idempotent")
	}
	if _, err := r.run(ctx, "verify"); err != nil {
		t.Fatal(err)
	}
	r.old, r.next = r.next, r.old
	if _, err := r.run(ctx, "apply"); err != nil {
		t.Fatal(err)
	}
	var row map[string]string
	if err := json.Unmarshal(seeds.data["secrets/map/t/s"], &row); err != nil {
		t.Fatal(err)
	}
	b, err := base64.StdEncoding.DecodeString(row["ciphertext"])
	if err != nil {
		t.Fatal(err)
	}
	plain, err := old.Open(nil, b[:12], b[12:], []byte("t/s\x00legacy"))
	if err != nil || string(plain) != "sample" {
		t.Fatal("lost data")
	}
}

func randBytes(t *testing.T) []byte {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}
