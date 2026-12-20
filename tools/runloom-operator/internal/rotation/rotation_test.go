package rotation

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"
)

// Fake merge-patch store with the same revision and null handling as Secrets.
type memory struct {
	items   map[string]kube.Secret
	fail    string
	version int
}

func (m *memory) Read(name string) (kube.Secret, error) { return m.items[name], nil }
func (m *memory) Patch(name string, v kube.Secret) error {
	if name == m.fail {
		return errors.New("interrupted write")
	}
	prev := m.items[name]
	if prev.Metadata.ResourceVersion != v.Metadata.ResourceVersion {
		return errors.New("conflict")
	}
	m.version++
	v.Metadata.ResourceVersion = strconv.Itoa(m.version)
	data := map[string][]byte{}
	for k, val := range prev.Data {
		data[k] = val
	}
	for k, val := range v.Data {
		if val == nil {
			delete(data, k)
		} else {
			data[k] = val
		}
	}
	v.Data = data
	m.items[name] = v
	return nil
}

const stateName = "demo-tokens-state"

func (m *memory) state(t *testing.T) state {
	var s state
	if err := json.Unmarshal(m.items[stateName].Data[journal], &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (m *memory) bundle(t *testing.T, role string) servicetoken.Bundle {
	var b servicetoken.Bundle
	if err := json.Unmarshal(
		m.items["demo-tokens-"+role].Data["credentials.json"],
		&b,
	); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFreshAndInterruptedRotation(t *testing.T) {
	m := &memory{items: map[string]kube.Secret{}}
	now := time.Now().UTC()
	day := 24 * time.Hour
	blocked := false
	p := policy{
		prefix:    "demo",
		bootstrap: "install",
		due:       75 * day,
		grace:     day,
		confirm: func(b map[string][]byte) error {
			if blocked {
				return errors.New("stale replica")
			}
			return nil
		},
	}
	run := func(at time.Duration, want string, fail bool) {
		t.Helper()
		err := p.reconcile(m, now.Add(at))
		if (err != nil) != fail || m.state(t).Phase != want {
			t.Fatalf("phase=%s err=%v want %s", m.state(t).Phase, err, want)
		}
		// Every published sender must be accepted by every receiver, even after
		// an interrupted write or a Helm upgrade.
		for _, sender := range servicetoken.Roles {
			token := m.bundle(t, sender).Token
			for _, receiver := range servicetoken.Roles {
				b := m.bundle(t, receiver)
				if !b.Current.Accepts(sender, token) && !b.Next.Accepts(sender, token) {
					t.Fatalf("%s rejected at %s", sender, receiver)
				}
			}
		}
	}
	run(0, "stable", false)
	first := m.bundle(t, "worker").Token
	p.bootstrap = "upgrade"
	run(day, "stable", false)
	if first != m.bundle(t, "worker").Token {
		t.Fatal("upgrade rotated token")
	}
	p.bootstrap = ""
	run(74*day, "stable", false)
	run(75*day, "preparing", false)
	next := m.state(t).Next["worker"]
	blocked = true
	run(75*day, "preparing", true)
	blocked = false
	m.fail = "demo-tokens-workflows"
	run(75*day, "switching", true)
	m.fail = ""
	p.bootstrap = "upgrade"
	run(75*day, "switching", false)
	if next != m.bundle(t, "worker").Token || next == first {
		t.Fatal("interrupted generation lost")
	}
	p.bootstrap = ""
	blocked = true
	run(76*day, "switching", true)
	blocked = false
	run(77*day, "grace", false)
	before := m.state(t).GraceUntil
	p.bootstrap = "upgrade"
	run(77*day+time.Hour, "grace", false)
	if !before.Equal(m.state(t).GraceUntil) {
		t.Fatal("grace changed during upgrade")
	}
	p.bootstrap = ""
	run(78*day-time.Second, "grace", false)
	blocked = true
	run(78*day, "grace", true)
	blocked = false
	run(78*day, "retiring", false)
	run(79*day, "stable", false)
	b := m.bundle(t, "auth")
	if b.Next != nil || b.Current.Accepts("worker", first) || !b.Current.Accepts("worker", next) {
		t.Fatal("bad retirement")
	}
	delete(m.items, stateName)
	p.bootstrap = "upgrade"
	if p.reconcile(m, now) == nil {
		t.Fatal("replaced lost journal")
	}
}

func TestLegacyAdoptionAndLock(t *testing.T) {
	m := &memory{items: map[string]kube.Secret{}}
	now := time.Now().UTC()
	p := policy{prefix: "demo", bootstrap: "upgrade", seedDir: t.TempDir()}
	if p.reconcile(m, now) == nil {
		t.Fatal("generated new tokens over missing legacy credentials")
	}
	old := generate()
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(p.seedDir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for role, token := range old {
		write(role, []byte(token+"\n"))
	}
	wrong, _ := json.Marshal(generate().trust())
	write("trust.json", wrong)
	if p.reconcile(m, now) == nil {
		t.Fatal("accepted wrong hashes")
	}
	trust, _ := json.Marshal(old.trust())
	write("trust.json", trust)
	if err := p.reconcile(m, now); err != nil {
		t.Fatal(err)
	}
	for role, token := range old {
		if m.bundle(t, role).Token != token {
			t.Fatal("legacy token changed")
		}
	}
	v := m.items[stateName]
	v.Data["lock"] = []byte(now.Add(time.Minute).Format(time.RFC3339))
	if p.reconcile(m, now) == nil {
		t.Fatal("concurrent job acquired lock")
	}
	if err := p.reconcile(m, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func TestEarlyRotationStillChecksAdoption(t *testing.T) {
	m := &memory{items: map[string]kube.Secret{}}
	now := time.Now().UTC()
	p := policy{
		prefix:    "demo",
		bootstrap: "install",
		due:       75 * 24 * time.Hour,
		grace:     24 * time.Hour,
		confirm:   func(map[string][]byte) error { return nil },
	}
	run := func(want string) {
		t.Helper()
		if err := p.reconcile(m, now); err != nil {
			t.Fatal(err)
		}
		if m.state(t).Phase != want {
			t.Fatal("unexpected phase")
		}
	}
	run("stable")
	p.bootstrap = ""
	p.rotateNow = true
	run("preparing")
	p.rotateNow = false
	run("switching")
	run("grace")
	p.retireNow = true
	p.confirm = func(map[string][]byte) error { return errors.New("stale worker") }
	if p.reconcile(m, now) == nil || m.state(t).Phase != "grace" {
		t.Fatal("skipped adoption")
	}
	p.confirm = func(map[string][]byte) error { return nil }
	run("retiring")
}
