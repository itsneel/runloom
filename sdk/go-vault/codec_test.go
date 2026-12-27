package vault_test

import (
	"encoding/base64"
	"testing"

	vault "github.com/itsneel/runloom/sdk/go-vault"
)

func TestLegacyFormatAndRecordIsolation(t *testing.T) {
	a, err := vault.NewCipher(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ known, context string }{
		{"t/k\x00origin", vault.Secret("t/k", "origin")},
		{"database:t/k", vault.Database("t/k")},
		{"oauth:t/k", vault.OAuth("t/k")},
		{"webhook\x00t\x00k", vault.Webhook("t", "k")},
	} {
		// Reproduce the original on-disk format independently of the SDK encoder.
		nonce := make([]byte, a.NonceSize())
		raw := a.Seal(nonce, nonce, []byte("sample"), []byte(tc.known))
		stored := base64.StdEncoding.EncodeToString(raw)
		value, err := vault.Open(a, stored, []byte(tc.context))
		if err != nil || string(value) != "sample" {
			t.Fatal("cannot read original format")
		}
		updated := vault.Seal(a, []byte(tc.context), value)
		if _, err = vault.Open(a, updated, []byte("another-record")); err == nil {
			t.Fatal("accepted the wrong record context")
		}
	}
}
