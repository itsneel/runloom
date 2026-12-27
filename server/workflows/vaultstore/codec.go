package vaultstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
)

// NewCipher requires the same 32-byte key as the Workflows service.
func NewCipher(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("vault key must contain exactly 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Secret binds a named secret to its team, name and optional legacy origin.
func Secret(id, origin string) string { return id + "\x00" + origin }

// Database binds a password to a team connection.
func Database(id string) string { return "database:" + id }

// OAuth distinguishes the session from the password on the same connection.
func OAuth(id string) string { return "oauth:" + id }

// Webhook binds a signing key or delivery to its team and full record ID.
func Webhook(team, id string) string { return "webhook\x00" + team + "\x00" + id }

// Seal prepends a fresh nonce and encodes the authenticated ciphertext as base64.
func Seal(a cipher.AEAD, aad, plain []byte) string {
	nonce := make([]byte, a.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(a.Seal(nonce, nonce, plain, aad))
}

// Open authenticates the stored ciphertext against its original record context.
func Open(a cipher.AEAD, encoded string, aad []byte) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(encoded)
	n := a.NonceSize()
	if err != nil || len(b) < n {
		return nil, errors.New("malformed ciphertext")
	}
	return a.Open(nil, b[:n], b[n:], aad)
}
