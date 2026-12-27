package recovery

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

func (o *operation) jobName(mode string) string { return "rl-" + mode + "-" + o.id[:24] }

func (o *operation) job(mode string) object {
	source := o.Fleet[0]
	var volumes, mounts []object
	for name, r := range map[string]reference{
		"old": source.Vault,
		"new": {o.keyName(), "encryption-key"},
		"db":  source.Database,
	} {
		volumes = append(volumes, object{"name": name, "secret": object{
			"secretName":  r.Name,
			"defaultMode": 0o440,
			"items":       []object{{"key": r.Key, "path": "value"}},
		}})
		mounts = append(
			mounts,
			object{"name": name, "mountPath": "/keys/" + name, "readOnly": true},
		)
	}
	args := []string{
		"vault", "migrate",
		"--mode", mode, "--driver", o.Policy["driver"], "--database", o.Policy["database"],
		"--url-file", "/keys/db/value", "--old", "/keys/old/value", "--new", "/keys/new/value",
	}
	if mode == "apply" {
		args = append(args, "--confirm-offline", o.Policy["database"])
	}
	container := object{
		"name": "vault", "image": o.Policy["operatorImage"],
		"imagePullPolicy": o.Policy["operatorPullPolicy"], "command": []string{"/runloom-operator"},
		"args": args, "volumeMounts": mounts, "securityContext": object{
			"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true,
			"capabilities": object{"drop": []string{"ALL"}},
		},
	}
	pod := object{
		"automountServiceAccountToken": false, "restartPolicy": "Never",
		"securityContext": object{
			"runAsNonRoot": true, "runAsUser": 65532, "fsGroup": 65532,
			"seccompProfile": object{"type": "RuntimeDefault"},
		},
		"containers": []object{container}, "volumes": volumes, "imagePullSecrets": o.Pull,
	}
	return object{
		"apiVersion": "batch/v1", "kind": "Job", "metadata": object{
			"name":   o.jobName(mode),
			"labels": object{"runloom.io/rotation": o.id[:32]},
		},
		"spec": object{
			"backoffLimit": 0, "activeDeadlineSeconds": 3600, "ttlSecondsAfterFinished": 86400,
			"template": object{"spec": pod},
		},
	}
}

func (o *operation) migrate(mode string) error {
	if err := o.stableSources(); err != nil {
		return err
	}
	if err := o.checkMaterial(); err != nil {
		return err
	}
	name := o.jobName(mode)
	for {
		if err := o.offline(); err != nil {
			return err
		}
		var job struct {
			Metadata metadata
			Status   struct {
				Conditions []struct{ Type, Status string }
			}
		}
		if err := o.get(&job, "job", name, "--ignore-not-found"); err != nil {
			return err
		}
		if job.Metadata.Name == "" {
			if err := o.create(o.job(mode)); err != nil {
				return err
			}
		} else if job.Metadata.Labels["runloom.io/rotation"] != o.id[:32] {
			return errors.New("unexpected job owner")
		}
		for _, cond := range job.Status.Conditions {
			if cond.Status != "True" {
				continue
			}
			switch cond.Type {
			case "Failed":
				return fmt.Errorf("inspect job %s, remove failed Job before retry", name)
			case "Complete":
				raw, err := o.kube(nil, "logs", "job/"+name)
				if err != nil {
					return err
				}
				return o.receipt(mode, string(raw))
			}
		}
		if err := o.pause(); err != nil {
			return err
		}
	}
}

func (o *operation) receipt(mode, line string) error {
	pattern := "^mode=" + mode + " checked=([1-9][0-9]*) remaining=([0-9]+) success=true$"
	m := regexp.MustCompile(pattern).FindStringSubmatch(strings.TrimSpace(line))
	if m == nil || mode != "check" && m[2] != "0" {
		return errors.New("invalid vault result")
	}
	if mode == "check" {
		if err := os.WriteFile(o.path("count"), []byte(m[1]), 0o600); err != nil {
			return err
		}
	} else {
		count, err := os.ReadFile(o.path("count"))
		if err != nil || string(count) != m[1] {
			return errors.New("encrypted field count changed")
		}
	}
	fmt.Println(m[0])
	return nil
}
