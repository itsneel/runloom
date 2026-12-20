// Package rotation implements a resumable, two-generation service-token handoff.
package rotation

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"
)

type store interface {
	Read(string) (kube.Secret, error)
	Patch(string, kube.Secret) error
}

type tokens map[string]string

func generate() tokens {
	t := tokens{}
	for _, role := range servicetoken.Roles {
		var b [32]byte
		rand.Read(b[:])
		t[role] = hex.EncodeToString(b[:])
	}
	return t
}

func (t tokens) trust() servicetoken.Trust {
	if t == nil {
		return nil
	}
	hashes := servicetoken.Trust{}
	for role, token := range t {
		hashes[role] = servicetoken.Hash(token)
	}
	return hashes
}

type state struct {
	Phase                 string
	Current, Next         tokens
	Activated, GraceUntil time.Time
}

func (s state) bundles() (map[string][]byte, error) {
	outgoing := s.Current
	switch s.Phase {
	case "stable", "retiring":
		if s.Next != nil {
			return nil, errors.New("unexpected pending credentials")
		}
	case "preparing", "switching", "grace":
		if s.Next == nil {
			return nil, errors.New("pending credentials missing")
		}
		if s.Phase != "preparing" {
			outgoing = s.Next
		}
		if s.Phase == "grace" && s.GraceUntil.IsZero() {
			return nil, errors.New("missing grace deadline")
		}
	default:
		return nil, errors.New("invalid rotation phase")
	}
	result := map[string][]byte{}
	for _, role := range servicetoken.Roles {
		b := servicetoken.Bundle{
			Token:   outgoing[role],
			Current: s.Current.trust(),
			Next:    s.Next.trust(),
		}
		if !b.ValidFor(role) {
			return nil, errors.New("invalid credential state")
		}
		data, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		result[role] = data
	}
	return result, nil
}

// A fresh installation has no dependencies on external service-token Secrets.
// On first enablement on upgrade we must exactly match the running old pods.
func seed(dir string) (tokens, error) {
	data, err := os.ReadFile(dir + "/trust.json")
	var trust servicetoken.Trust
	if err != nil || json.Unmarshal(data, &trust) != nil || len(trust) != len(servicetoken.Roles) {
		return nil, errors.New("upgrade requires the existing service trust registry")
	}
	t := tokens{}
	for _, role := range servicetoken.Roles {
		token, err := servicetoken.StaticToken(dir + "/" + role)
		if err != nil || !trust.Accepts(role, token) {
			return nil, fmt.Errorf(
				"existing %s token missing or does not match trust registry",
				role,
			)
		}
		t[role] = token
	}
	return t, nil
}

type policy struct {
	prefix, bootstrap, seedDir string
	due, grace                 time.Duration
	rotateNow, retireNow       bool
	confirm                    func(map[string][]byte) error
}

const journal = "rotation.json"

// Write intent before changing any pod Secret. An interrupted run always
// finishes distributing the same generation before advancing the state.
func (p policy) publish(k store, bundles map[string][]byte) (bool, error) {
	changed := false
	for _, role := range servicetoken.Roles {
		name := p.prefix + "-tokens-" + role
		obj, err := k.Read(name)
		if err != nil {
			return false, err
		}
		if bytes.Equal(obj.Data["credentials.json"], bundles[role]) {
			continue
		}
		obj.Data = map[string][]byte{"credentials.json": bundles[role]}
		if err := k.Patch(name, obj); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

// The lock outlives the Job active deadline. The API enforces resourceVersion
// on every write, including simultaneous manual and scheduled invocations.
func (p policy) reconcile(k store, now time.Time) (err error) {
	name := p.prefix + "-tokens-state"
	obj, err := k.Read(name)
	if err != nil {
		return err
	}
	if raw := obj.Data["lock"]; len(raw) > 0 {
		until, e := time.Parse(time.RFC3339, string(raw))
		if e != nil || now.Before(until) {
			return errors.New("another service token job holds the rotation lock")
		}
	}
	lock := now.Add(10 * time.Minute).Format(time.RFC3339)
	obj.Data = map[string][]byte{"lock": []byte(lock)}
	if err = k.Patch(name, obj); err != nil {
		return err
	}
	readLocked := func() (kube.Secret, error) {
		item, e := k.Read(name)
		if e == nil && string(item.Data["lock"]) != lock {
			e = errors.New("lost service token rotation lock")
		}
		return item, e
	}
	defer func() {
		item, e := readLocked()
		if e == nil {
			item.Data = map[string][]byte{"lock": nil}
			e = k.Patch(name, item)
		}
		if err == nil {
			err = e
		}
	}()
	obj, err = readLocked()
	if err != nil {
		return err
	}
	var s state
	if raw := obj.Data[journal]; len(raw) > 0 {
		if json.Unmarshal(raw, &s) != nil {
			return errors.New("invalid service token journal")
		}
		bundles, e := s.bundles()
		if e != nil {
			return e
		}
		changed, e := p.publish(k, bundles)
		if e != nil {
			return e
		}
		log.Printf("service tokens: phase=%s", s.Phase)
		if p.bootstrap != "" || changed {
			return nil
		}
		if (p.rotateNow && s.Phase != "stable") || (p.retireNow && s.Phase != "grace") {
			return errors.New("requested rotation action is invalid for this phase")
		}
		if s.Phase == "stable" && !p.rotateNow && now.Before(s.Activated.Add(p.due)) {
			return nil
		}
		if s.Phase == "grace" && !p.retireNow && now.Before(s.GraceUntil) {
			return nil
		}
		// No change to trust or the sending token if any replica is absent, stale,
		// not ready or still running the previous version of the service.
		if e = p.confirm(bundles); e != nil {
			return e
		}
		switch s.Phase {
		case "stable":
			s.Next = generate()
			s.Phase = "preparing"
		case "preparing":
			s.Phase = "switching"
		case "switching":
			s.Phase = "grace"
			s.Activated = now
			s.GraceUntil = now.Add(p.grace)
		case "grace":
			s = state{Phase: "retiring", Current: s.Next, Activated: s.Activated}
		case "retiring":
			s.Phase = "stable"
		}
	} else {
		if p.bootstrap == "" {
			return errors.New("missing token journal; restore it before rotating")
		}
		for _, role := range servicetoken.Roles {
			v, e := k.Read(p.prefix + "-tokens-" + role)
			if e != nil {
				return e
			}
			if len(v.Data) > 0 {
				return errors.New(
					"missing journal for existing service identities; restore from backup",
				)
			}
		}
		s.Phase = "stable"
		switch p.bootstrap {
		case "install":
			s.Current = generate()
			s.Activated = now
		case "upgrade":
			s.Current, err = seed(p.seedDir)
			if err != nil {
				return err
			}
		default:
			return errors.New("invalid service token bootstrap mode")
		}
	}
	bundles, err := s.bundles()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	obj.Data = map[string][]byte{journal: raw}
	if err = k.Patch(name, obj); err != nil {
		return err
	}
	log.Printf("service tokens: publishing phase=%s", s.Phase)
	_, err = p.publish(k, bundles)
	return err
}
