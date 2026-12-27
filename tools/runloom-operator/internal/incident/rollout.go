package incident

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/itsneel/runloom/runloom-operator/internal/vault"
)

type secret struct {
	Metadata  metadata
	Data      map[string][]byte
	Immutable bool
}

func (o *operation) keyName() string { return "rl-keys-" + o.id[:24] }

func (o *operation) ring(step string) reference {
	key := "active.json"
	if step == "stage" {
		key = "stage.json"
	}
	return reference{o.keyName(), key}
}

func (o *operation) newVault() reference {
	name := o.keyName()
	if o.Policy["external"] == "true" {
		name += "-vault"
	}
	return reference{name, "encryption-key"}
}

func (o *operation) material(ref reference) ([]byte, error) {
	var s secret
	if err := o.get(&s, "secret", ref.Name); err != nil {
		return nil, err
	}
	if len(s.Data[ref.Key]) == 0 {
		return nil, errors.New("empty source secret")
	}
	return s.Data[ref.Key], nil
}

func (o *operation) bundle() (secret, error) {
	var s secret
	if err := o.get(&s, "secret", o.keyName(), "--ignore-not-found"); err != nil {
		return s, err
	}
	if s.Metadata.Name != "" &&
		(!s.Immutable || s.Metadata.Labels["runloom.io/rotation"] != o.id[:32] ||
			len(s.Data["encryption-key"]) != 32 || len(s.Data["stage.json"]) == 0 ||
			len(s.Data["active.json"]) == 0) {
		return s, errors.New("unexpected rotation secret")
	}
	return s, nil
}

// One immutable Secret makes retry after a lost create response idempotent.
// Consumers project exactly one key per volume, including during the staged rollout.
func (o *operation) prepare() error {
	s, err := o.bundle()
	if err != nil || s.Metadata.Name != "" {
		return err
	}
	w := o.Fleet[0]
	old, err := o.material(w.Vault)
	if err != nil {
		return err
	}
	defer clear(old)
	var ring []byte
	if w.Ring.Name != "" {
		ring, err = o.material(w.Ring)
		if err != nil {
			return err
		}
		defer clear(ring)
	}
	data, err := vault.Prepare(old, ring)
	if err != nil {
		return err
	}
	return o.create(object{
		"apiVersion": "v1", "kind": "Secret", "immutable": true,
		"metadata": object{"name": o.keyName(), "labels": object{"runloom.io/rotation": o.id[:32]}},
		"data":     data,
	})
}

func (o *operation) guard(step string) error {
	_, err := o.command(nil, o.Guard, step, o.Context, o.Namespace, o.Release, o.dir)
	return err
}

func (o *operation) mounted(step string, ready bool) error {
	live, err := o.fleet()
	if err != nil || len(live) != len(o.Fleet) {
		return errors.New("incomplete rollout")
	}
	for i, w := range live {
		expected := o.Fleet[i]
		expected.Ring = o.ring(step)
		if step == "restore" {
			expected.Vault = o.newVault()
		}
		if !ready {
			expected.Replicas = w.Replicas
		}
		if w != expected {
			return fmt.Errorf("check mounts and replicas for %s", w.Name)
		}
	}
	return nil
}

func (o *operation) rollout(step string) error {
	if err := o.recheck(); err != nil {
		return err
	}
	s, err := o.bundle()
	if err != nil {
		return err
	}
	if err := o.checkMaterial(); err != nil {
		return err
	}
	ring := o.ring(step)
	v := object{"executionSecurity": object{
		"existingKeyringSecret": ring.Name, "keyringSecretKey": ring.Key,
	}}
	if step == "restore" && o.Policy["external"] == "true" {
		// The deployment adapter must stage the provider copy before any cutover.
		target, e := o.material(o.newVault())
		if e != nil || !bytes.Equal(target, s.Data["encryption-key"]) {
			return errors.New("external vault target must contain the verified key")
		}
		v["workflowSecrets"] = object{
			"secretKey":      "encryption-key",
			"externalSecret": object{"enabled": true, "targetName": o.newVault().Name},
		}
	} else if step == "restore" {
		v["workflowSecrets"] = object{
			"existingSecret": o.keyName(), "secretKey": "encryption-key",
			"externalSecret": object{"enabled": false},
		}
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	values := o.path(step + ".json")
	if err = os.WriteFile(values, data, 0o600); err != nil {
		return err
	}
	if o.Deploy != "" {
		_, err = o.command(nil, o.Deploy, step, o.Context, o.Namespace, o.Release, values)
	} else {
		_, err = o.command(nil, "helm", "upgrade", o.Release, o.Chart, "--kube-context", o.Context,
			"--namespace", o.Namespace, "--reuse-values", "--values", values, "--timeout", "15m")
	}
	if err != nil {
		return err
	}
	if err = o.mounted(step, false); err != nil {
		return err
	}
	for _, w := range o.Fleet {
		if step == "restore" {
			_, err = o.kube(
				nil,
				"scale",
				"deployment",
				w.Name,
				fmt.Sprintf("--replicas=%d", w.Replicas),
			)
			if err != nil {
				return err
			}
		}
		if _, err = o.kube(
			nil,
			"rollout",
			"status",
			"deployment/"+w.Name,
			"--timeout=15m",
		); err != nil {
			return err
		}
	}
	if err = o.mounted(step, true); err != nil {
		return err
	}
	// rollout status may finish before old pods have terminated.
	for range 120 {
		var pods struct {
			Items []struct {
				Metadata struct{ DeletionTimestamp *string }
			}
		}
		if err = o.get(&pods, "pods", "-l", o.selector()); err != nil {
			return err
		}
		stable := true
		for _, pod := range pods.Items {
			if pod.Metadata.DeletionTimestamp != nil {
				stable = false
				break
			}
		}
		if stable {
			return nil
		}
		if err = o.pause(); err != nil {
			return err
		}
	}
	return errors.New("old replicas still terminating")
}

func (o *operation) checkMaterial() error {
	s, err := o.bundle()
	if err != nil || s.Metadata.Name == "" {
		return errors.New("missing rotation material")
	}
	raw, err := os.ReadFile(o.path("rotation.uid"))
	if err != nil || !bytes.Equal(raw, []byte(s.Metadata.UID)) {
		return errors.New("rotation secret identity changed")
	}
	return nil
}
