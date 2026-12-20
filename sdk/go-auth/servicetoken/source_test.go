package servicetoken

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectedReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.json")
	mount := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path+".new", data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".new", path); err != nil {
			t.Fatal(err)
		}
	}
	old, newToken := strings.Repeat("a", 32), strings.Repeat("b", 32)
	oldTrust, next := Trust{}, Trust{}
	for _, r := range Roles {
		oldTrust[r] = Hash(old + r)
		next[r] = Hash(newToken + r)
	}
	encode := func(b Bundle) []byte {
		data, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	first := Bundle{Token: old + "worker", Current: oldTrust}
	mount(encode(first))
	src, err := Open("worker", func(name string) string {
		if name == "RUNLOOM_SERVICE_RELOAD_SECONDS" {
			return "1"
		}
		return path
	})
	if err != nil {
		t.Fatal(err)
	}
	init := src.active.Load()
	if !src.refresh() || src.active.Load() != init {
		t.Fatal("reread unchanged file")
	}
	for _, bad := range [][]byte{
		[]byte("{"),
		encode(Bundle{Token: newToken + "worker", Current: oldTrust}),
		encode(Bundle{Token: old + "auth", Current: oldTrust}),
	} {
		mount(bad)
		if src.refresh() || src.active.Load() != init {
			t.Fatal("accepted invalid replacement")
		}
	}
	both := Bundle{Token: old + "worker", Current: oldTrust, Next: next}
	mount(encode(both))
	if !src.refresh() || !src.Accepts("auth", old+"auth") ||
		!src.Accepts("auth", newToken+"auth") ||
		src.Accepts("auth", newToken+"management") {
		t.Fatal("bad overlap")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mux := http.NewServeMux()
	src.interval = 5 * time.Millisecond
	src.Register(ctx, mux)
	final := encode(Bundle{Token: newToken + "worker", Current: next})
	mount(final)
	until := time.Now().Add(3 * time.Second)
	for src.Token() != newToken+"worker" && time.Now().Before(until) {
		time.Sleep(time.Millisecond)
	}
	if src.Token() != newToken+"worker" || src.Accepts("auth", old+"auth") {
		t.Fatal("did not retire old token")
	}
	req := httptest.NewRequest("GET", ProbePath, nil)
	nonce := strings.Repeat("a", 64)
	req.Header.Set("X-Runloom-Challenge", nonce)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 204 || w.Header().Get("X-Runloom-Proof") != Proof(sha256.Sum256(final), nonce) {
		t.Fatal("wrong adoption proof")
	}
}
