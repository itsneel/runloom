// Package certificates issues private workload credentials from a short-lived
// Kubernetes Job. No signing keys are mounted into serving processes.
package certificates

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
)

const day = 24 * time.Hour

type (
	material map[string][]byte
	secret   = kube.Secret
)

type store interface {
	read(string) (secret, error)
	patch(string, secret) error
}

type policy struct {
	prefix                      string
	caDays, leafDays, renewDays int
	roles                       []string
}

func issue(name string, now time.Time, days int, ca *tls.Certificate) ([]byte, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: name},
		NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(time.Duration(days) * day),
		KeyUsage: x509.KeyUsageDigitalSignature, BasicConstraintsValid: true,
	}
	parent, signer := tmpl, key
	if ca == nil {
		tmpl.IsCA = true
		tmpl.MaxPathLenZero = true
		tmpl.KeyUsage |= x509.KeyUsageCertSign
	} else {
		parent = ca.Leaf
		signer = ca.PrivateKey.(*ecdsa.PrivateKey)
		tmpl.DNSNames = []string{name}
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
			x509.ExtKeyUsageClientAuth,
		}
		if parent.NotAfter.Before(tmpl.NotAfter) {
			tmpl.NotAfter = parent.NotAfter
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, signer)
	if err != nil {
		return nil, nil, err
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(
			&pem.Block{Type: "CERTIFICATE", Bytes: der},
		), pem.EncodeToMemory(
			&pem.Block{Type: "PRIVATE KEY", Bytes: raw},
		), nil
}

func authority(data material, prefix string) (tls.Certificate, error) {
	pair, err := tls.X509KeyPair(data[prefix+".crt"], data[prefix+".key"])
	if err != nil || pair.Leaf == nil || !pair.Leaf.IsCA {
		return pair, errors.New("invalid signing authority")
	}
	if _, ok := pair.PrivateKey.(*ecdsa.PrivateKey); !ok {
		return pair, errors.New("invalid signing key")
	}
	return pair, nil
}

func (p policy) reconcile(s store, now time.Time) error {
	if p.renewDays < 1 || p.renewDays >= p.leafDays || p.caDays <= p.leafDays+p.renewDays ||
		p.caDays > 36500 {
		return errors.New(
			"require 0 < renewBeforeDays < certificateValidityDays and caValidityDays > " +
				"certificateValidityDays + renewBeforeDays",
		)
	}
	root := p.prefix + "-mtls-ca"
	ca, err := s.read(root)
	if err != nil {
		return err
	}
	if len(ca.Data) == 0 {
		// An empty Secret is expected only at initial bootstrap. Do not silently
		// replace a lost CA for an installation that already has service identities.
		for _, role := range p.roles {
			existing, err := s.read(p.prefix + "-mtls-" + role)
			if err != nil {
				return err
			}
			if len(existing.Data) > 0 {
				return errors.New("signing authority missing for existing identities")
			}
		}
		cert, key, err := issue(root, now, p.caDays, nil)
		if err != nil {
			return err
		}
		ca.Data = material{"ca.crt": cert, "ca.key": key}
		if err := s.patch(root, ca); err != nil {
			return err
		}
		ca, err = s.read(root)
		if err != nil {
			return err
		}
	}
	active, err := authority(ca.Data, "ca")
	if err != nil {
		return err
	}
	// Stage the next root before leaf renewal could exceed the active root's
	// lifetime. Persist keys first so an interrupted batch resumes consistently.
	cutoff := now.Add(time.Duration(p.leafDays+p.renewDays) * day)
	if !active.Leaf.NotAfter.After(cutoff) && len(ca.Data["next.crt"]) == 0 {
		cert, key, err := issue(root, now, p.caDays, nil)
		if err != nil {
			return err
		}
		ca.Data["next.crt"], ca.Data["next.key"] = cert, key
		if err := s.patch(root, ca); err != nil {
			return err
		}
		ca, err = s.read(root)
		if err != nil {
			return err
		}
	}
	bundle := slices.Concat(ca.Data["ca.crt"], ca.Data["next.crt"])
	staged := len(ca.Data["next.crt"]) > 0
	promote := false
	if staged {
		next, err := authority(ca.Data, "next")
		if err != nil {
			return err
		}
		if raw := ca.Data["distributed"]; len(raw) > 0 {
			at, err := strconv.ParseInt(string(raw), 10, 64)
			if err != nil {
				return errors.New("invalid CA distribution time")
			}
			if !now.Before(time.Unix(at, 0).Add(time.Hour)) {
				active = next
				promote = true
			}
		}
	}
	// Keep both roots during and after switching every leaf. A subsequent
	// reconciliation retires the previous trust anchor.
	if !staged && len(ca.Data["retire"]) > 0 {
		at, err := strconv.ParseInt(string(ca.Data["retire"]), 10, 64)
		if err != nil {
			return err
		}
		if now.Before(time.Unix(at, 0)) {
			bundle = slices.Concat(bundle, ca.Data["previous.crt"])
		}
	}
	for _, role := range p.roles {
		if err := p.ensureLeaf(s, role, active, bundle, now); err != nil {
			return fmt.Errorf("%s: %w", role, err)
		}
	}
	if promote {
		ca.Data["previous.crt"] = ca.Data["ca.crt"]
		ca.Data["retire"] = []byte(strconv.FormatInt(now.Add(day).Unix(), 10))
		ca.Data["ca.crt"], ca.Data["ca.key"] = ca.Data["next.crt"], ca.Data["next.key"]
		ca.Data["next.crt"], ca.Data["next.key"], ca.Data["distributed"] = nil, nil, nil
		return s.patch(root, ca)
	}
	if staged && len(ca.Data["distributed"]) == 0 {
		ca.Data["distributed"] = []byte(strconv.FormatInt(now.Unix(), 10))
		return s.patch(root, ca)
	}
	return nil
}

func (p policy) ensureLeaf(
	s store,
	role string,
	ca tls.Certificate,
	bundle []byte,
	now time.Time,
) error {
	name := p.prefix + "-" + role
	id := p.prefix + "-mtls-" + role
	item, err := s.read(id)
	if err != nil {
		return err
	}
	pair, err := tls.X509KeyPair(item.Data["tls.crt"], item.Data["tls.key"])
	if err != nil || pair.Leaf == nil || pair.Leaf.VerifyHostname(name) != nil ||
		pair.Leaf.CheckSignatureFrom(ca.Leaf) != nil ||
		now.Before(pair.Leaf.NotBefore) ||
		!pair.Leaf.NotAfter.After(now.Add(time.Duration(p.renewDays)*day)) ||
		pair.Leaf.NotAfter.After(now.Add(time.Duration(p.leafDays)*day)) {
		cert, key, err := issue(name, now, p.leafDays, &ca)
		if err != nil {
			return err
		}
		item.Data = material{"tls.crt": cert, "tls.key": key}
	} else if bytes.Equal(
		item.Data["ca.crt"],
		bundle,
	) {
		return nil
	}
	item.Data["ca.crt"] = bundle
	return s.patch(id, item)
}
