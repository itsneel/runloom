package webhooks

import (
	"encoding/base64"
	"net/http"
	"testing"
	"time"
)

func TestVerify(t *testing.T) {
	h := http.Header{
		"Webhook-Id":        {"evt_example"},
		"Webhook-Timestamp": {"1800000000"},
		"Webhook-Signature": {"v1,unrelated v1,tLAQK07IOS6T3fxFUFXor9asdNjdD9rfFAcUC5aXKQA="},
	}
	k := "whsec_" + base64.StdEncoding.EncodeToString(make([]byte, 32))
	now := time.Unix(1800000000, 0)
	if !Verify(h, []byte("{}"), k, now) || Verify(h, []byte("{ }"), k, now) ||
		Verify(h, []byte("{}"), k, now.Add(301*time.Second)) ||
		Verify(h, []byte("{}"), k, now.Add(-301*time.Second)) {
		t.Fatal("rotation, timestamp or raw body verification failed")
	}
}

func TestVerifyRunloom(t *testing.T) {
	h := http.Header{
		"Webhook-Id":        {"evt_example"},
		"Webhook-Timestamp": {"1800000000"},
		"Webhook-Signature": {
			"sha256=5a1de264ed3b87bc760bc433fecdace9e9617a3585e3bb1b41d42e6a5732ad87",
		},
	}
	k := "whsec_" + base64.StdEncoding.EncodeToString(make([]byte, 32))
	now := time.Unix(1800000000, 0)
	if !VerifyRunloom(h, []byte("{}"), k, now) || VerifyRunloom(h, []byte("{ }"), k, now) ||
		VerifyRunloom(h, []byte("{}"), k, now.Add(301*time.Second)) {
		t.Fatal("default signature verification failed")
	}
	h.Add("Webhook-Id", "evt_example")
	if VerifyRunloom(h, []byte("{}"), k, now) {
		t.Fatal("duplicate event ID accepted")
	}
}
