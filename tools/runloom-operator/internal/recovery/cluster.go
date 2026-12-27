package recovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"sort"
	"strings"
	"time"
)

type object = map[string]any

type metadata struct {
	Name, UID string
	Labels    map[string]string
}

type config struct {
	Metadata metadata
	Data     map[string]string
}

type workload struct {
	Name, UID, Image      string
	Replicas              int
	Vault, Ring, Database reference
}

type reference struct{ Name, Key string }

type deployment struct {
	Metadata metadata
	Spec     struct {
		Replicas int
		Template struct {
			Spec struct {
				Containers       []struct{ Image string }
				ImagePullSecrets []map[string]string
				Volumes          []struct {
					Name   string
					Secret struct {
						SecretName string
						Items      []struct{ Key, Path string }
					}
				}
			}
		}
	}
}

// Never forward process errors or output to the terminal. They can contain secrets.
func (o *operation) command(input []byte, program string, args ...string) ([]byte, error) {
	// #nosec G204 -- fixed tools or reviewed absolute adapter paths, never a shell
	cmd := exec.CommandContext(o.ctx, program, args...)
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("operator command %s failed: %w", program, err)
	}
	return out, nil
}

func (o *operation) kube(input []byte, args ...string) ([]byte, error) {
	flags := []string{"--context", o.Context, "--namespace", o.Namespace}
	return o.command(input, "kubectl", append(flags, args...)...)
}

func (o *operation) get(dest any, args ...string) error {
	raw, err := o.kube(nil, append(append([]string{"get"}, args...), "-o", "json")...)
	if err != nil {
		return fmt.Errorf("read %s: %w", args[0], err)
	}
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dest)
}

func (o *operation) create(resource object) error {
	raw, err := json.Marshal(resource)
	if err != nil {
		return err
	}
	_, err = o.kube(raw, "create", "-f", "-")
	return err
}

func (o *operation) policy() (config, error) {
	var c config
	err := o.get(&c, "configmap", o.Release+"-recovery")
	if err != nil || c.Metadata.UID == "" ||
		(o.Users && (c.Data["users"] != "true" || c.Data["realm"] != "runloom")) ||
		(o.Vault && c.Data["vault"] != "true") {
		return c, errors.New("missing or disabled release recovery policy")
	}
	return c, nil
}

func (o *operation) selector() string {
	return "app.kubernetes.io/instance=" + o.Release +
		",app.kubernetes.io/component in (workflows,worker,webhook-worker)"
}

func (o *operation) fleet() ([]workload, error) {
	var list struct{ Items []deployment }
	if err := o.get(&list, "deployments", "-l", o.selector()); err != nil {
		return nil, err
	}
	var result []workload
	seen := map[string]bool{}
	for _, d := range list.Items {
		role := d.Metadata.Labels["app.kubernetes.io/component"]
		spec := d.Spec.Template.Spec
		if seen[role] || len(spec.Containers) != 1 {
			return nil, errors.New("unexpected workload topology")
		}
		seen[role] = true
		w := workload{
			Name: d.Metadata.Name, UID: d.Metadata.UID, Replicas: d.Spec.Replicas,
			Image: spec.Containers[0].Image,
		}
		for _, v := range spec.Volumes {
			if len(v.Secret.Items) != 1 {
				continue
			}
			ref := reference{v.Secret.SecretName, v.Secret.Items[0].Key}
			switch v.Name {
			case "workflow-secrets":
				w.Vault = ref
			case "payload-keyring":
				w.Ring = ref
			case "database":
				w.Database = ref
			}
		}
		if w.Vault.Name == "" || w.Database.Name == "" {
			return nil, errors.New("missing secret mount")
		}
		if role == "workflows" {
			o.Pull = spec.ImagePullSecrets
			result = append([]workload{w}, result...)
		} else {
			result = append(result, w)
		}
	}
	if !seen["workflows"] || !seen["worker"] {
		return nil, errors.New("missing workloads")
	}
	tail := result[1:]
	sort.Slice(tail, func(i, j int) bool { return tail[i].Name < tail[j].Name })
	return result, nil
}

func (o *operation) inspect() error {
	b, err := o.command(nil, "kubectl", "config", "current-context")
	if err != nil {
		return err
	}
	o.Context = strings.TrimSpace(string(b))
	c, err := o.policy()
	if err != nil {
		return err
	}
	o.PolicyID, o.Policy = c.Metadata.UID, c.Data
	if !o.Vault {
		return nil
	}
	if strings.TrimSpace(c.Data["operatorImage"]) == "" || c.Data["operatorPullPolicy"] == "" {
		return errors.New("upgrade the recovery chart to configure the vault migration operator")
	}
	if c.Data["external"] == "true" && o.Deploy == "" {
		return errors.New("external secrets require a provider-aware --deploy adapter")
	}
	if c.Data["database"] == "" ||
		(c.Data["driver"] != "postgres" && c.Data["driver"] != "mongodb") {
		return errors.New("require hosted PostgreSQL or MongoDB")
	}
	if o.Fleet, err = o.fleet(); err != nil {
		return err
	}
	source := o.Fleet[0]
	for _, w := range o.Fleet {
		if w.Database != source.Database || w.Vault != source.Vault || w.Ring != source.Ring ||
			w.Replicas < 1 {
			return errors.New("require consistent active workloads")
		}
	}
	if o.Source, err = o.sources(); err != nil {
		return err
	}
	if o.GuardHash, err = fileHash(o.Guard); err != nil {
		return err
	}
	if o.DeployHash, err = fileHash(o.Deploy + o.Chart); err != nil {
		return err
	}
	if o.Deploy == "" {
		raw, e := o.command(nil, "helm", "show", "chart", o.Chart)
		if e != nil || !strings.Contains("\n"+string(raw), "\nname: runloom\n") ||
			!strings.Contains("\n"+string(raw), "\nversion: "+o.Policy["chart"]+"\n") {
			return errors.New("supply deployed chart version")
		}
	}
	return err
}

func (o *operation) sources() (map[string]string, error) {
	versions := map[string]string{}
	w := o.Fleet[0]
	for _, ref := range []reference{w.Database, w.Vault, w.Ring} {
		if ref.Name == "" {
			continue
		}
		b, err := o.kube(
			nil,
			"get",
			"secret",
			ref.Name,
			"-o",
			"jsonpath={.metadata.uid}/{.metadata.resourceVersion}",
		)
		if err != nil || len(b) < 3 {
			return nil, errors.New("cannot verify source secrets")
		}
		versions[ref.Name] = string(b)
	}
	return versions, nil
}

func (o *operation) stableSources() error {
	current, err := o.sources()
	if err != nil || !maps.Equal(current, o.Source) {
		return errors.New("source secrets changed")
	}
	return nil
}

func (o *operation) recheck() error {
	c, err := o.policy()
	if err != nil || o.PolicyID != c.Metadata.UID || !maps.Equal(o.Policy, c.Data) {
		return errors.New("cluster or release policy changed")
	}
	if !o.Vault {
		return nil
	}
	hashes := map[string]string{o.Guard: o.GuardHash, o.Deploy + o.Chart: o.DeployHash}
	for path, want := range hashes {
		if path != "" {
			if h, e := fileHash(path); e != nil || h != want {
				return errors.New("adapter changed")
			}
		}
	}
	var hpa struct {
		Items []struct {
			Spec struct{ ScaleTargetRef struct{ Name string } }
		}
	}
	if err = o.get(&hpa, "hpa"); err != nil {
		return err
	}
	live, err := o.fleet()
	if err != nil || len(live) != len(o.Fleet) {
		return errors.New("fleet changed")
	}
	for i, w := range live {
		target := o.Fleet[i]
		if w.UID != target.UID || w.Image != target.Image || w.Database != target.Database ||
			(w.Vault != target.Vault && w.Vault != o.newVault()) ||
			(w.Ring != target.Ring && w.Ring != o.ring("stage") && w.Ring != o.ring("activate")) {
			return errors.New("unreviewed deployment change")
		}
		for _, h := range hpa.Items {
			if h.Spec.ScaleTargetRef.Name == w.Name {
				return errors.New("suspend affected autoscalers")
			}
		}
	}
	return nil
}

func (o *operation) lockName() string { return o.Release + "-recovery-lock" }

func (o *operation) lock() error {
	var c config
	if err := o.get(&c, "configmap", o.lockName(), "--ignore-not-found"); err != nil {
		return err
	}
	if c.Metadata.Name != "" {
		if c.Data["id"] != o.id {
			return errors.New("another recovery holds the release lock")
		}
		return nil
	}
	return o.create(object{
		"apiVersion": "v1", "kind": "ConfigMap", "immutable": true,
		"metadata": object{"name": o.lockName()}, "data": object{"id": o.id},
	})
}

func (o *operation) unlock() error {
	var c config
	if err := o.get(&c, "configmap", o.lockName(), "--ignore-not-found"); err != nil {
		return err
	}
	if c.Data["id"] != o.id {
		return nil
	}
	_, err := o.kube(nil, "delete", "configmap", o.lockName())
	return err
}

func (o *operation) drain() error {
	if err := o.recheck(); err != nil {
		return err
	}
	if err := o.mounted("activate", false); err != nil {
		return err
	}
	for _, w := range o.Fleet {
		if _, err := o.kube(nil, "scale", "deployment", w.Name, "--replicas=0"); err != nil {
			return err
		}
	}
	for range 120 {
		if err := o.offline(); err == nil {
			return nil
		}
		if err := o.pause(); err != nil {
			return err
		}
	}
	return errors.New("workloads still running")
}

func (o *operation) offline() error {
	live, err := o.fleet()
	if err != nil || len(live) != len(o.Fleet) {
		return errors.New("unexpected workload count")
	}
	for i, w := range live {
		target := o.Fleet[i]
		target.Replicas = 0
		target.Ring = o.ring("activate")
		if w != target {
			return errors.New("expected stopped workloads with original vault")
		}
	}
	var pods struct{ Items []object }
	if err = o.get(&pods, "pods", "-l", o.selector()); err != nil {
		return err
	}
	if len(pods.Items) > 0 {
		return errors.New("waiting for workload shutdown")
	}
	return nil
}

func (o *operation) pause() error {
	select {
	case <-o.ctx.Done():
		return o.ctx.Err()
	case <-time.After(2 * time.Second):
		return nil
	}
}
