// Package incident coordinates one explicitly approved recovery from a trusted workstation.
package incident

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/recovery"
)

type options struct {
	Namespace, Release, URL, Token, Guard, Chart, Deploy string
	Vault, Users, Email                                  bool
}

type plan struct {
	options
	Context, PolicyID, Accounts, Created string
	Policy                               map[string]string
	Fleet                                []workload
	Pull                                 []map[string]string
	Source                               map[string]string
	GuardHash, DeployHash                string
}

type operation struct {
	plan
	ctx     context.Context
	dir, id string
}

// Run plans by default. No destructive phase is reachable without an exact plan match.
func Run(args []string) error {
	if len(args) < 2 {
		return errors.New("missing command")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	o := operation{ctx: ctx}
	apply, confirm, err := o.args(args)
	if err != nil {
		return err
	}
	if confirm == "status" && !apply {
		return o.status()
	}
	if apply {
		return o.resume(confirm)
	}
	return o.inventory()
}

func steps(vault, users, email bool) []string {
	var s []string
	if vault {
		s = append(s, "enter")
	}
	if users {
		s = append(s, "reset")
	}
	if vault {
		s = append(
			s,
			"prepare",
			"stage",
			"activate",
			"drain",
			"backup",
			"check",
			"apply",
			"verify",
			"restore",
			"validate",
		)
	}
	if email {
		s = append(s, "email")
	}
	if vault {
		s = append(s, "exit")
	}
	return s
}

func sequence(actions []string, done map[string]bool, run func(string) error) error {
	for _, step := range actions {
		if !done[step] {
			if err := run(step); err != nil {
				return fmt.Errorf("stopped at %s: %w", step, err)
			}
		}
	}
	return nil
}

func digest(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }

func fileHash(path string) (string, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- private operator input
	if err != nil {
		return "", err
	}
	return digest(b), nil
}

func (o *operation) args(args []string) (bool, string, error) {
	fs := flag.NewFlagSet("incident", flag.ContinueOnError)
	fs.StringVar(&o.Namespace, "namespace", "", "target namespace")
	fs.StringVar(&o.Release, "release", "runloom", "Helm release")
	fs.StringVar(&o.dir, "state", "", "new private directory for planning, reuse for apply/status")
	fs.StringVar(&o.URL, "url", "", "private Keycloak base URL")
	fs.StringVar(&o.Token, "token-file", "", "absolute short-lived admin credential file")
	fs.StringVar(&o.Guard, "guard", "", "absolute maintenance and backup adapter")
	fs.StringVar(&o.Chart, "chart", "", "absolute path to the matching packaged chart (.tgz)")
	fs.StringVar(&o.Deploy, "deploy", "", "absolute GitOps deployment adapter instead of Helm")
	fs.BoolVar(&o.Email, "send-email", false, "send recovery links after successful recovery")
	fs.BoolVar(&o.Users, "reset-passwords", false, "invalidate realm passwords and sessions")
	fs.BoolVar(&o.Vault, "rotate-encryption", false, "rotate execution and vault keys")
	all := fs.Bool("all", false, "confirm realm scope for users reset-passwords")
	logout := fs.Bool("logout-sessions", false, "always performed with a password reset")
	apply := fs.Bool("apply", false, "execute a reviewed plan")
	confirm := fs.String("confirm", "", "reviewed plan digest")
	if err := fs.Parse(args[2:]); err != nil {
		return false, "", err
	}
	if fs.NArg() != 0 || o.dir == "" || *apply != (*confirm != "") {
		return false, "", errors.New("require --state and paired --apply --confirm for mutation")
	}
	dir, err := filepath.Abs(o.dir)
	if err != nil {
		return false, "", err
	}
	o.dir = dir
	switch strings.Join(args[:2], " ") {
	case "incident status":
		if *apply || fs.NFlag() != 1 {
			return false, "", errors.New("status accepts only --state")
		}
		return false, "status", nil
	case "incident recover":
		if *all {
			return false, "", errors.New("use --reset-passwords")
		}
	case "users reset-passwords":
		if !*all || o.Vault {
			return false, "", errors.New("require --all without encryption flags")
		}
		o.Users = true
	case "vault rotate":
		if o.Users || *all {
			return false, "", errors.New("use incident recover to combine actions")
		}
		o.Vault = true
	default:
		return false, "", errors.New("unknown incident operation")
	}
	valid := regexp.MustCompile("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$")
	if !valid.MatchString(o.Namespace) || !valid.MatchString(o.Release) || (!o.Users && !o.Vault) {
		return false, "", errors.New("require namespace, release and an action")
	}
	if !o.Users && (o.Email || *logout) || o.Users && (!filepath.IsAbs(o.Token) || o.URL == "") {
		return false, "", errors.New("password recovery requires --url and absolute --token-file")
	}
	if o.Vault && (!filepath.IsAbs(o.Guard) || (o.Chart == "") == (o.Deploy == "") ||
		!filepath.IsAbs(o.Chart+o.Deploy)) {
		return false, "", errors.New("require absolute --guard and either --chart or --deploy")
	}
	return *apply, *confirm, nil
}

func (o *operation) path(name string) string { return filepath.Join(o.dir, name) }

func (o *operation) passwords(mode string) error {
	return recovery.Run(o.ctx, []string{
		"--mode", mode, "--state", o.path("users"),
		"--url", o.URL, "--token-file", o.Token, "--confirm", o.Accounts,
	})
}

func (o *operation) inventory() error {
	o.Created = time.Now().UTC().Format(time.RFC3339Nano)
	if err := o.inspect(); err != nil {
		return err
	}
	if err := os.Mkdir(o.dir, 0o700); err != nil {
		return err
	}
	if o.Users {
		if err := o.passwords("plan"); err != nil {
			return err
		}
		var err error
		o.Accounts, err = fileHash(o.path("users/plan.json"))
		if err != nil {
			return err
		}
	}
	raw, err := json.MarshalIndent(o.plan, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(o.path("incident.json"), raw, 0o600); err != nil {
		return err
	}
	fmt.Printf("Review %s, including all targets and steps %v\nconfirm=%s\n",
		o.path("incident.json"), steps(o.Vault, o.Users, o.Email), digest(raw))
	return nil
}

func (o *operation) readPlan() error {
	raw, err := os.ReadFile(o.path("incident.json"))
	if err != nil {
		return err
	}
	o.id = digest(raw)
	return json.Unmarshal(raw, &o.plan)
}

func (o *operation) status() error {
	if err := o.readPlan(); err != nil {
		return err
	}
	fmt.Printf("plan=%s namespace=%s release=%s\n", o.id, o.Namespace, o.Release)
	done, err := o.progress()
	if err != nil {
		return err
	}
	for _, step := range steps(o.Vault, o.Users, o.Email) {
		fmt.Printf("%s completed=%t\n", step, done[step])
	}
	if o.Users {
		return o.passwords("report")
	}
	return nil
}

func (o *operation) progress() (map[string]bool, error) {
	done := map[string]bool{}
	gap := false
	for _, step := range steps(o.Vault, o.Users, o.Email) {
		raw, err := os.ReadFile(o.path(step + ".done"))
		if errors.Is(err, os.ErrNotExist) {
			gap = true
			continue
		}
		if gap || err != nil || !strings.HasPrefix(string(raw), o.id+" ") {
			return nil, errors.New("invalid checkpoint")
		}
		done[step] = true
	}
	return done, nil
}

func (o *operation) resume(confirm string) (result error) {
	opt := o.options
	if err := o.readPlan(); err != nil {
		return err
	}
	if o.id != confirm || o.options != opt {
		return errors.New("plan or options changed")
	}
	dir, err := os.Open(o.dir)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, dir.Close()) }()
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}
	done, err := o.progress()
	if err != nil {
		return err
	}
	actions := steps(o.Vault, o.Users, o.Email)
	if done[actions[len(actions)-1]] {
		return o.unlock()
	}
	if err = o.recheck(); err != nil {
		return err
	}
	if o.Users {
		h, e := fileHash(o.path("users/plan.json"))
		if e != nil || h != o.Accounts {
			return errors.New("changed password inventory")
		}
	}
	if o.Vault && !done["verify"] {
		if err = o.stableSources(); err != nil {
			return err
		}
	}
	if o.Vault && done["prepare"] {
		if err = o.checkMaterial(); err != nil {
			return err
		}
	}
	if err = o.lock(); err != nil {
		return err
	}
	if err = sequence(actions, done, func(step string) error {
		fmt.Println("starting", step)
		if problem := o.execute(step); problem != nil {
			return problem
		}
		data := o.id + " " + time.Now().UTC().Format(time.RFC3339Nano)
		if problem := os.WriteFile(o.path("checkpoint.tmp"), []byte(data), 0o600); problem != nil {
			return problem
		}
		return os.Rename(o.path("checkpoint.tmp"), o.path(step+".done"))
	}); err != nil {
		return err
	}
	return o.unlock()
}

func (o *operation) execute(step string) error {
	switch step {
	case "email", "reset":
		return o.passwords(step)
	case "backup":
		if err := o.offline(); err != nil {
			return err
		}
		if err := o.guard(step); err != nil {
			return err
		}
		if o.Policy["external"] == "true" {
			s, e := o.bundle()
			target, problem := o.material(o.newVault())
			if e != nil || problem != nil || !bytes.Equal(target, s.Data["encryption-key"]) {
				return errors.New("stage the external target before migration")
			}
		}
		return nil
	case "enter", "validate", "exit":
		return o.guard(step)
	case "prepare":
		if err := o.stableSources(); err != nil {
			return err
		}
		if err := o.prepare(); err != nil {
			return err
		}
		s, err := o.bundle()
		if err != nil || s.Metadata.UID == "" {
			return errors.New("missing bundle")
		}
		return os.WriteFile(o.path("rotation.uid"), []byte(s.Metadata.UID), 0o600)
	case "stage", "activate", "restore":
		return o.rollout(step)
	case "drain":
		return o.drain()
	case "check", "apply", "verify":
		return o.migrate(step)
	default:
		return errors.New("unknown phase")
	}
}
