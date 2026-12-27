// Package kube provides the narrowly scoped Secret operations used by Runloom Jobs.
package kube

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const account = "/var/run/secrets/kubernetes.io/serviceaccount/"

type Client struct {
	client      *http.Client
	base, token string
}

// Helm pre-creates the named Secrets. Only read and compare-and-swap patch
// are required. Never log Kubernetes response bodies or credential material.
func (k Client) request(name string, patch *Secret) (Secret, error) {
	var result Secret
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
	req, err := http.NewRequest(method, k.base+"secrets/"+name, bytes.NewReader(body))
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
func (k Client) Read(name string) (Secret, error)  { return k.request(name, nil) }
func (k Client) Patch(name string, v Secret) error { _, err := k.request(name, &v); return err }

func New() (Client, error) {
	token, err := os.ReadFile(account + "token")
	if err != nil {
		return Client{}, err
	}
	ns, err := os.ReadFile(account + "namespace")
	if err != nil {
		return Client{}, err
	}
	crt, err := os.ReadFile(account + "ca.crt")
	if err != nil {
		return Client{}, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(crt) {
		return Client{}, errors.New("invalid Kubernetes CA")
	}
	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return Client{
		client,
		"https://kubernetes.default.svc/api/v1/namespaces/" + strings.TrimSpace(string(ns)) + "/",
		strings.TrimSpace(string(token)),
	}, nil
}

type Secret struct {
	Immutable bool `json:"immutable,omitempty"`
	Metadata  struct {
		ResourceVersion string `json:"resourceVersion"`
	} `json:"metadata"`
	Data map[string][]byte `json:"data"`
}

// Pods returns only the information needed to verify individual replicas.
// Reject a partial response rather than mistaking it for the whole fleet.
type Pod struct {
	Metadata struct {
		Name              string
		Labels            map[string]string
		DeletionTimestamp *string
	}
	Status struct {
		Phase, PodIP string
		Conditions   []struct{ Type, Status string }
	}
}

func (k Client) Pods(selector string) ([]Pod, error) {
	req, err := http.NewRequest(
		http.MethodGet,
		k.base+"pods?labelSelector="+url.QueryEscape(selector),
		nil,
	)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+k.token)
	res, err := k.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list service replicas: HTTP %d", res.StatusCode)
	}
	var list struct {
		Metadata struct{ Continue string }
		Items    []Pod
	}
	if json.NewDecoder(res.Body).Decode(&list) != nil || list.Metadata.Continue != "" {
		return nil, errors.New("incomplete replica inventory")
	}
	return list.Items, nil
}
