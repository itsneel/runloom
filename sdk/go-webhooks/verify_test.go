package webhooks

import (
	"encoding/base64"
	"net/http"
	"testing"
	"time"
)

func TestVerify(t *testing.T) {
	h := http.Header{"Webhook-Id": {"evt_example"}, "Webhook-Timestamp": {"1800000000"}, "Webhook-Signature": {"v1,unrelated v1,tLAQK07IOS6T3fxFUFXor9asdNjdD9rfFAcUC5aXKQA="}}
	k := "whsec_" + base64.StdEncoding.EncodeToString(make([]byte, 32))
	now := time.Unix(1800000000, 0)
	if !Verify(h, []byte("{}"), k, now) || Verify(h, []byte("{ }"), k, now) || Verify(h, []byte("{}"), k, now.Add(301*time.Second)) || Verify(h, []byte("{}"), k, now.Add(-301*time.Second)) {
		t.Fatal("rotation, timestamp or raw body verification failed")
	}
}
