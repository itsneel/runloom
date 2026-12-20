// Package servicetls protects Runloom's private HTTP connections. Never use
// this transport for customer destinations, identity providers or webhooks.
package servicetls

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const Directory = "/var/run/runloom-mtls"

// Identity is empty when internal mTLS is disabled.
type Identity struct{ Name, Dir string }

func Mounted(name string) Identity { return Identity{name, Directory} }

// Kubernetes swaps the ..data symlink atomically. Read one generation, including
// the trust bundle, on each new handshake. Never fall back to system roots.
func (i Identity) load() (*tls.Config, error) {
	dir := i.Dir
	if target, err := filepath.EvalSymlinks(filepath.Join(dir, "..data")); err == nil {
		dir = target
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"))
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	data, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil || !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("invalid internal CA bundle")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	if err := leaf.VerifyHostname(i.Name); err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates:           []tls.Certificate{pair},
		RootCAs:                roots,
		ClientCAs:              roots,
		MinVersion:             tls.VersionTLS13,
		SessionTicketsDisabled: true,
	}, nil
}

type secureTransport struct{ base *http.Transport }

func (t secureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		return nil, errors.New("internal mTLS requires HTTPS")
	}
	return t.base.RoundTrip(r)
}
func (t secureTransport) CloseIdleConnections() { t.base.CloseIdleConnections() }

func (i Identity) Transport(base *http.Transport) http.RoundTripper {
	if i.Name == "" {
		if base == nil {
			return http.DefaultTransport
		}
		return base
	}
	if base == nil {
		base = &http.Transport{IdleConnTimeout: 60 * time.Second}
	}
	t := base.Clone()
	t.Proxy = nil
	t.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		cfg, err := i.load()
		if err != nil {
			return nil, err
		}
		d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 10 * time.Second}, Config: cfg}
		return d.DialContext(ctx, network, addr)
	}
	return secureTransport{t}
}

func (i Identity) serverConfig() *tls.Config {
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		SessionTicketsDisabled: true,
		ClientAuth:             tls.RequireAndVerifyClientCert,
		GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
			cfg, err := i.load()
			if err != nil {
				return nil, err
			}
			cfg.ClientAuth = tls.RequireAndVerifyClientCert
			return cfg, nil
		},
	}
}

// Match the authenticated peer to the claimed service before the existing
// bearer-token and operation checks. Gateway and assistant calls use user auth.
func (i Identity) bind(next http.Handler) http.Handler {
	prefix := i.Name[:strings.LastIndexByte(i.Name, '-')+1]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Runloom-Service") != "" || strings.HasPrefix(r.URL.Path, "/internal/") {
			role := r.Header.Get("X-Runloom-Service")
			if role == "" || r.TLS == nil || len(r.TLS.VerifiedChains) == 0 ||
				r.TLS.VerifiedChains[0][0].VerifyHostname(prefix+role) != nil {
				http.Error(w, "service identity mismatch", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (i Identity) Serve(s *http.Server) error {
	if i.Name == "" {
		return s.ListenAndServe()
	}
	if _, err := i.load(); err != nil {
		return err
	}
	s.TLSConfig = i.serverConfig()
	s.Handler = i.bind(s.Handler)
	return s.ListenAndServeTLS("", "")
}

// Probe connects to this pod, even before the Service has ready endpoints.
func Probe(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "mtls-probe" {
		return false, 0
	}
	if len(args) != 4 || (args[2] != "8080" && args[2] != "8081") ||
		(args[3] != "/healthz" && args[3] != "/readyz" && args[3] != "/readyz/vault") {
		return true, 2
	}
	cfg, err := Mounted(args[1]).load()
	if err != nil {
		return true, 1
	}
	cfg.ServerName = args[1]
	client := http.Client{
		Transport: &http.Transport{TLSClientConfig: cfg},
		Timeout:   4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Get("https://127.0.0.1:" + args[2] + args[3])
	if err != nil {
		return true, 1
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		return true, 1
	}
	return true, 0
}
