// Package servicetoken loads Runloom's private service credentials. One Source
// is shared by all inbound and outbound adapters in a process.
package servicetoken

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var Roles = [...]string{"auth", "management", "workflows", "worker"}

type (
	Trust    map[string]string
	Verifier interface{ Accepts(role, token string) bool }
)

func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (t Trust) Accepts(role, token string) bool {
	return subtle.ConstantTimeCompare([]byte(t[role]), []byte(Hash(token))) == 1
}

func (t Trust) valid(managed bool) bool {
	if len(t) == 0 {
		return false
	}
	seen := map[string]bool{}
	for name, hash := range t {
		switch name {
		case "auth", "management", "workflows", "worker":
		default:
			return false
		}
		raw, err := hex.DecodeString(hash)
		if err != nil || len(raw) != sha256.Size ||
			(managed && (seen[hash] || strings.ToLower(hash) != hash)) {
			return false
		}
		seen[hash] = true
	}
	return true
}

// Bundle is projected as one file. Only this role's outgoing token is present.
type Bundle struct {
	Token   string
	Current Trust
	Next    Trust `json:"next,omitempty"`
}

func (b Bundle) ValidFor(role string) bool {
	if len(b.Token) < 32 || strings.ContainsAny(b.Token, " \r\n\t") ||
		len(b.Current) != len(Roles) ||
		!b.Current.valid(true) {
		return false
	}
	if b.Next != nil {
		if len(b.Next) != len(Roles) || !b.Next.valid(true) {
			return false
		}
		for _, a := range b.Current {
			for _, c := range b.Next {
				if a == c {
					return false
				}
			}
		}
	}
	return b.Current.Accepts(role, b.Token) || b.Next.Accepts(role, b.Token)
}

type snapshot struct {
	Bundle
	digest [sha256.Size]byte
	info   os.FileInfo
}
type Source struct {
	active     atomic.Pointer[snapshot]
	path, role string
	interval   time.Duration
}

func (s *Source) Token() string { return s.active.Load().Token }
func (s *Source) Accepts(role, token string) bool {
	v := s.active.Load()
	digest := Hash(token)
	accepted := subtle.ConstantTimeCompare([]byte(v.Current[role]), []byte(digest))
	if v.Next != nil {
		accepted |= subtle.ConstantTimeCompare([]byte(v.Next[role]), []byte(digest))
	}
	return accepted == 1
}

func StaticToken(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil || len(strings.TrimSpace(string(b))) < 32 {
		return "", errors.New("service credential file is missing or invalid")
	}
	return strings.TrimSpace(string(b)), nil
}

// Open retains file-based Compose and operator-managed installations when no
// reload interval is configured. No watcher is started until Register.
func Open(role string, value func(string) string) (*Source, error) {
	s := &Source{role: role, path: value("RUNLOOM_SERVICE_TOKEN_FILE")}
	if raw := value("RUNLOOM_SERVICE_RELOAD_SECONDS"); raw != "" {
		sec, err := strconv.Atoi(raw)
		if err != nil || sec < 1 || sec > 3600 {
			return nil, errors.New("invalid service token reload interval")
		}
		s.interval = time.Duration(sec) * time.Second
		if !s.refresh() {
			return nil, errors.New("invalid service credential bundle")
		}
		return s, nil
	}
	v := &snapshot{}
	var err error
	v.Token, err = StaticToken(s.path)
	if err != nil {
		return nil, err
	}
	if role != "worker" {
		b, err := os.ReadFile(value("RUNLOOM_SERVICE_TRUST_FILE"))
		if err != nil || json.Unmarshal(b, &v.Current) != nil || !v.Current.valid(false) {
			return nil, errors.New("invalid service trust file")
		}
	}
	s.active.Store(v)
	return s, nil
}

// Kubernetes atomically replaces projected files. On an unchanged mount this
// costs a single stat per process per interval, independent of team count.
func (s *Source) refresh() bool {
	info, err := os.Stat(s.path)
	if err != nil {
		return false
	}
	if prev := s.active.Load(); prev != nil && os.SameFile(info, prev.info) &&
		info.ModTime() == prev.info.ModTime() &&
		info.Size() == prev.info.Size() {
		return true
	}
	data, err := os.ReadFile(s.path)
	v := &snapshot{info: info, digest: sha256.Sum256(data)}
	if err != nil || json.Unmarshal(data, &v.Bundle) != nil || !v.ValidFor(s.role) {
		return false
	}
	s.active.Store(v)
	return true
}

const ProbePath = "/healthz/service-token"

// Proof binds the challenge to the exact snapshot in use, including both
// the outgoing token and all accepted hashes. No credential leaves the pod.
func Proof(digest [sha256.Size]byte, nonce string) string {
	mac := hmac.New(sha256.New, digest[:])
	mac.Write([]byte(nonce))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Source) Register(ctx context.Context, mux *http.ServeMux) {
	if s.interval == 0 {
		return
	}
	mux.HandleFunc("GET "+ProbePath, func(w http.ResponseWriter, r *http.Request) {
		nonce := r.Header.Get("X-Runloom-Challenge")
		if len(nonce) != 64 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Runloom-Proof", Proof(s.active.Load().digest, nonce))
		w.WriteHeader(http.StatusNoContent)
	})
	go func() {
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !s.refresh() {
					log.Print("service token reload failed; retaining last valid credentials")
				}
			}
		}
	}()
}
