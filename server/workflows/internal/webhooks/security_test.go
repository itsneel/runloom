package webhooks

import (
	"encoding/base64"
	"os"
	"testing"
	"time"

	"github.com/itsneel/runloom/workflows/internal/access"
)

func TestSigningAndIsolation(t *testing.T) {
	file := t.TempDir() + "/key"
	if err := os.WriteFile(file, make([]byte, 32), 0o600); err != nil {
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
	if _, err = d.Rotate(
		vault,
		"a",
		"",
		time.Hour,
	); err != nil || d.Previous == "" ||
		d.Key == d.Previous {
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

func TestHexSigningFormat(t *testing.T) {
	// Independently computed with the complete whsec_ text as the key.
	const want = "sha256=9685f45fa50a7f26f4bd72c1c033c551cb25cd0f0223387343c78b0869445f8f"
	config := &Signing{"body", "hex", "X-Event-MAC", "sha256="}
	if got := config.signature(make([]byte, 32), "ignored", "0", []byte("{}")); got != want {
		t.Fatal("raw body signature did not match the known vector")
	}
	d := Destination{
		Name:    "Receiver",
		URL:     "https://example.org",
		Status:  "active",
		Signing: config,
	}
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	d.Headers = map[string]string{"x-event-mac": "fake"}
	if d.Validate() == nil {
		t.Fatal("signature override")
	}
	d.Headers = nil
	d.Auth = Auth{Type: "api_key", Header: "X-EVENT-MAC", Secret: "key"}
	if d.Validate() == nil {
		t.Fatal("API key would overwrite the signature")
	}
	d.Auth = Auth{}
	d.Signing.Encoding = "unsupported"
	if d.Validate() == nil {
		t.Fatal("unknown signing format")
	}
}

func TestSignatureSettings(t *testing.T) {
	for _, name := range []string{
		"Webhook-Id",
		"Webhook-Timestamp",
		"Content-Length",
		"X-Runloom-Event",
		"Cookie",
		"Connection",
		"Authorization",
		"Content-Type",
		"bad header",
		"host",
		"Idempotency-Key",
		"",
	} {
		s := DefaultSigning()
		s.Header = name
		if s.validate() == nil {
			t.Errorf("allowed %q", name)
		}
	}
	s := DefaultSigning()
	s.Prefix = "bad\r\n"
	if s.validate() == nil {
		t.Error("invalid prefix accepted")
	}
	s.Prefix = ""
	s.Content = "unexpected"
	if s.validate() == nil {
		t.Error("invalid signed content accepted")
	}
}
