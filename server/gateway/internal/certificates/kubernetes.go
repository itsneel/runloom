package certificates

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const account = "/var/run/secrets/kubernetes.io/serviceaccount/"

type kube struct {
	client      *http.Client
	base, token string
}

// Helm pre-creates the named Secrets. Only read and compare-and-swap patch
// are required. Never log Kubernetes response bodies or credential material.
func (k kube) request(name string, patch *secret) (secret, error) {
	var result secret
	method := http.MethodGet
	var body []byte
	if patch != nil {
		if patch.Metadata.ResourceVersion == "" {
			return result, errors.New("missing resource version")
		}
		method = http.MethodPatch
		var err error
		body, err = json.Marshal(patch)
		if err != nil {
			return result, err
		}
	}
	req, err := http.NewRequest(method, k.base+name, bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+k.token)
	if patch != nil {
		req.Header.Set("Content-Type", "application/merge-patch+json")
	}
	res, err := k.client.Do(req)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return result, fmt.Errorf("%s secret %s: HTTP %d", method, name, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&result); err != nil {
		return result, errors.New("invalid Secret response")
	}
	return result, nil
}
func (k kube) read(name string) (secret, error)  { return k.request(name, nil) }
func (k kube) patch(name string, v secret) error { _, err := k.request(name, &v); return err }

func Run(args []string) error {
	var p policy
	flags := flag.NewFlagSet("mtls-rotate", flag.ContinueOnError)
	flags.StringVar(&p.prefix, "prefix", "", "release service prefix")
	flags.IntVar(&p.caDays, "ca-days", 3650, "CA lifetime")
	flags.IntVar(&p.leafDays, "cert-days", 90, "service certificate lifetime")
	flags.IntVar(&p.renewDays, "renew-days", 30, "renewal window")
	assistant := flags.Bool("assistant", false, "include assistant")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || p.prefix == "" || strings.ContainsAny(p.prefix, "/?#") {
		return errors.New("invalid rotation parameters")
	}
	p.roles = []string{"api", "auth", "workflows", "management", "worker"}
	if *assistant {
		p.roles = append(p.roles, "assistant")
	}
	token, err := os.ReadFile(account + "token")
	if err != nil {
		return err
	}
	ns, err := os.ReadFile(account + "namespace")
	if err != nil {
		return err
	}
	crt, err := os.ReadFile(account + "ca.crt")
	if err != nil {
		return err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(crt) {
		return errors.New("invalid Kubernetes CA")
	}
	client := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	k := kube{client, "https://kubernetes.default.svc/api/v1/namespaces/" + strings.TrimSpace(string(ns)) + "/secrets/", strings.TrimSpace(string(token))}
	return p.reconcile(k, time.Now().UTC().Truncate(time.Second))
}
