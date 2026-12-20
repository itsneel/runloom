// Package webhooks verifies Runloom HTTP signatures before parsing a request.
package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Verify authenticates the original request bytes and rejects timestamps outside
// a five-minute window. Callers must also deduplicate Webhook-Id durably.
func Verify(header http.Header, body []byte, secret string, now time.Time) bool {
	id, stamp := header.Get("Webhook-Id"), header.Get("Webhook-Timestamp")
	seconds, e := strconv.ParseInt(stamp, 10, 64)
	if id == "" || e != nil || seconds < now.Unix()-300 || seconds > now.Unix()+300 ||
		!strings.HasPrefix(secret, "whsec_") {
		return false
	}
	key, e := base64.StdEncoding.DecodeString(secret[6:])
	if e != nil || len(key) != 32 {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + stamp + "."))
	mac.Write(body)
	expected := []byte("v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	for _, value := range strings.Fields(header.Get("Webhook-Signature")) {
		if hmac.Equal([]byte(value), expected) {
			return true
		}
	}
	return false
}

// VerifyRunloom verifies the default Hex signature for new Runloom destinations.
// Pass the complete displayed key and the unmodified body. Deduplicate Webhook-Id
// after verification. Use Verify for existing Standard Webhooks destinations.
func VerifyRunloom(header http.Header, body []byte, secret string, now time.Time) bool {
	for _, name := range []string{"Webhook-Id", "Webhook-Timestamp", "Webhook-Signature"} {
		if len(header.Values(name)) != 1 {
			return false
		}
	}
	id, stamp := header.Get("Webhook-Id"), header.Get("Webhook-Timestamp")
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if id == "" || strings.ContainsAny(id, "., \t") || err != nil ||
		strconv.FormatInt(seconds, 10) != stamp ||
		seconds < now.Unix()-300 ||
		seconds > now.Unix()+300 ||
		!strings.HasPrefix(secret, "whsec_") {
		return false
	}
	key, err := base64.StdEncoding.DecodeString(secret[6:])
	if err != nil || len(key) != 32 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(id + "." + stamp + "."))
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(header.Get("Webhook-Signature")), []byte(expected))
}
