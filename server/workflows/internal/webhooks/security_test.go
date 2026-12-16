package webhooks

import (
	"encoding/base64"
	"github.com/itsneel/runloom/workflows/internal/access"
	"os"
	"testing"
	"time"
)

func TestSigningAndIsolation(t *testing.T) {
	file := t.TempDir() + "/key"
	if err := os.WriteFile(file, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	vault, _ := access.NewSecretVault(nil, file)
	d := Target{Destination: Destination{ID: "wh_a"}}
	secret, err := d.Rotate(vault, "a", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	k, err := vault.OpenWebhook("a", d.ID, d.Key)
	if err != nil || secret != "whsec_"+base64.StdEncoding.EncodeToString(k) {
		t.Fatal("key")
	}
	if _, err = vault.OpenWebhook("b", d.ID, d.Key); err == nil {
		t.Fatal("cross team")
	}
	if _, err = d.Rotate(vault, "a", "", time.Hour); err != nil || d.Previous == "" || d.Key == d.Previous {
		t.Fatal("rotation")
	}
	if sign(k, "1", "2", []byte("{}")) == sign(k, "1", "2", []byte("{ }")) {
		t.Fatal("signature must cover exact bytes")
	}
}
func TestHeaderProtection(t *testing.T) {
	d := Destination{Name: "target", URL: "https://example.org", Status: "active"}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d.Headers = map[string]string{"webhook-signature": "fake"}
	if d.Validate() == nil {
		t.Fatal("signature override")
	}
}
