package certificates

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/itsneel/runloom/sdk/go-auth/servicetls"
)

type memory struct {
	items  map[string]secret
	writes int
	fail   string
}

func (m *memory) read(name string) (secret, error) {
	var copy secret
	b, _ := json.Marshal(m.items[name])
	err := json.Unmarshal(b, &copy)
	return copy, err
}

func (m *memory) patch(name string, v secret) error {
	if m.fail == name {
		return errors.New("simulated interrupted job")
	}
	m.writes++
	v.Metadata.ResourceVersion = fmt.Sprint(m.writes)
	m.items[name] = v
	return nil
}

func TestRotation(t *testing.T) {
	s := &memory{items: map[string]secret{}}
	p := policy{"demo", 150, 90, 30, []string{"auth", "workflows", "worker"}}
	now := time.Now().UTC().Truncate(time.Second)
	run := func(d int) {
		t.Helper()
		if err := p.reconcile(s, now.Add(time.Duration(d)*day)); err != nil {
			t.Fatal(err)
		}
	}
	run(0)
	original := s.items["demo-mtls-auth"].Data
	run(1)
	if s.writes != 4 {
		t.Fatalf("unexpected reissue: %d writes", s.writes)
	}
	s.fail = "demo-mtls-workflows"
	if err := p.reconcile(s, now.Add(30*day)); err == nil {
		t.Fatal("expected interruption")
	}
	if len(s.items["demo-mtls-ca"].Data["distributed"]) > 0 {
		t.Fatal("premature promotion")
	}
	s.fail = ""
	run(31)
	both := s.items["demo-mtls-auth"].Data
	if !bytes.Equal(original["tls.crt"], both["tls.crt"]) ||
		bytes.Count(both["ca.crt"], []byte("BEGIN CERTIFICATE")) != 2 {
		t.Fatal("missing overlap")
	}
	run(32)
	rotated := s.items["demo-mtls-auth"].Data
	if bytes.Equal(original["tls.key"], rotated["tls.key"]) {
		t.Fatal("leaf was not rotated")
	}
	run(34)
	if bytes.Count(s.items["demo-mtls-worker"].Data["ca.crt"], []byte("BEGIN CERTIFICATE")) != 1 {
		t.Fatal("old root still trusted")
	}
	s.items["demo-mtls-ca"] = secret{}
	if err := p.reconcile(s, now.Add(35*day)); err == nil {
		t.Fatal("replaced a lost CA")
	}
}

func TestLeafRenewal(t *testing.T) {
	s := &memory{items: map[string]secret{}}
	p := policy{"demo", 3650, 90, 30, []string{"auth", "worker"}}
	now := time.Now().UTC().Truncate(time.Second)
	for _, d := range []int{0, 59, 60, 61} {
		if err := p.reconcile(s, now.Add(time.Duration(d)*day)); err != nil {
			t.Fatal(err)
		}
		expected := 3
		if d >= 60 {
			expected = 5
		}
		if s.writes != expected {
			t.Fatalf("day %d: got %d writes", d, s.writes)
		}
	}
}

func TestMutualTLS(t *testing.T) {
	s := &memory{items: map[string]secret{}}
	p := policy{"demo", 3650, 90, 30, []string{"auth", "workflows"}}
	now := time.Now().UTC().Truncate(time.Second)
	if err := p.reconcile(s, now); err != nil {
		t.Fatal(err)
	}
	mount := func(dir, role string) {
		for k, v := range s.items["demo-mtls-"+role].Data {
			if err := os.WriteFile(filepath.Join(dir, k), v, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	server := servicetls.Identity{Name: "demo-auth", Dir: t.TempDir()}
	client := servicetls.Identity{Name: "demo-workflows", Dir: t.TempDir()}
	mount(server.Dir, "auth")
	mount(client.Dir, "workflows")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	srv := http.Server{
		Addr: addr,
		Handler: http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) },
		),
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(&srv) }()
	defer func() { srv.Close(); <-done }()
	for n := 0; n < 100; n++ {
		if conn, e := net.DialTimeout("tcp", addr, time.Second); e == nil {
			conn.Close()
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The service SAN must match, even with a valid client identity.
	transport := client.Transport(nil)
	req, _ := http.NewRequest("GET", "https://"+addr+"/internal/v1/test", nil)
	if _, err := transport.RoundTrip(req); err == nil {
		t.Fatal("accepted wrong server name")
	}
	req.URL.Scheme = "http"
	if _, err := transport.RoundTrip(req); err == nil {
		t.Fatal("allowed plaintext")
	}
	call := func(role string, withCert bool) int {
		roots, err := authority(s.items["demo-mtls-ca"].Data, "ca")
		if err != nil {
			t.Fatal(err)
		}
		cfg := &tls.Config{ServerName: server.Name, RootCAs: x509.NewCertPool()}
		cfg.RootCAs.AddCert(roots.Leaf)
		if withCert {
			pair, err := tls.LoadX509KeyPair(
				filepath.Join(client.Dir, "tls.crt"),
				filepath.Join(client.Dir, "tls.key"),
			)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Certificates = []tls.Certificate{pair}
		}
		c := http.Client{
			Transport: &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true},
			Timeout:   time.Second,
		}
		r, _ := http.NewRequest("GET", "https://"+addr+"/internal/v1/test", nil)
		r.Header.Set("X-Runloom-Service", role)
		res, err := c.Do(r)
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}
	if call("workflows", false) != 0 || call("auth", true) != 403 ||
		call("workflows", true) != 204 {
		t.Fatal("incorrect peer authentication")
	}
	s.items = map[string]secret{}
	if err := p.reconcile(s, now); err != nil {
		t.Fatal(err)
	}
	mount(client.Dir, "workflows")
	if call("workflows", true) != 0 {
		t.Fatal("accepted unknown root")
	}
	mount(server.Dir, "auth")
	if call("workflows", true) != 204 {
		t.Fatal("did not reload server certificate and CA")
	}
}
