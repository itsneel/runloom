package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
)

// Signing describes the single signature sent by a configurable destination.
// A missing configuration on a stored destination denotes Standard Webhooks.
type Signing struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
	Header   string `json:"header"`
	Prefix   string `json:"prefix"`
}

func DefaultSigning() *Signing {
	return &Signing{
		Content:  "id_timestamp_body",
		Encoding: "hex",
		Header:   "Webhook-Signature",
		Prefix:   "sha256=",
	}
}

var (
	signatureHeader = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]{0,99}$`)
	signaturePrefix = regexp.MustCompile(`^[!-~]{0,32}$`)
)

func (s *Signing) validate() error {
	if s == nil {
		return nil
	}
	switch s.Content {
	case "id_timestamp_body", "timestamp_body", "body":
	default:
		return errors.New("invalid webhook signed content")
	}
	if s.Encoding != "hex" && s.Encoding != "base64" {
		return errors.New("invalid webhook signature encoding")
	}
	if !signaturePrefix.MatchString(s.Prefix) {
		return errors.New("invalid webhook signature prefix")
	}
	h := strings.ToLower(s.Header)
	if !signatureHeader.MatchString(s.Header) || strings.HasPrefix(h, "x-runloom-") ||
		strings.HasPrefix(h, "proxy-") ||
		strings.HasPrefix(h, "sec-") {
		return errors.New("invalid webhook signature header")
	}
	switch h {
	case "webhook-id",
		"webhook-timestamp",
		"idempotency-key",
		"user-agent",
		"content-type",
		"host",
		"connection",
		"content-length",
		"transfer-encoding",
		"trailer",
		"upgrade",
		"te",
		"expect",
		"authorization",
		"cookie",
		"set-cookie",
		"accept-encoding",
		"origin",
		"referer":
		return errors.New("reserved webhook signature header")
	}
	return nil
}

// A receiver can use the complete displayed key as UTF-8 text, including whsec_.
func (s Signing) signature(key []byte, id, ts string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(signingSecret(key)))
	if s.Content == "id_timestamp_body" {
		mac.Write([]byte(id + "."))
	}
	if s.Content != "body" {
		mac.Write([]byte(ts + "."))
	}
	mac.Write(body)
	if s.Encoding == "base64" {
		return s.Prefix + base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	return s.Prefix + hex.EncodeToString(mac.Sum(nil))
}
