// Command runloom-recovery performs private, explicitly confirmed password recovery
// for the Runloom realm. It never runs during installation or normal application startup.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

type plan struct {
	RealmURL string    `json:"realm_url"`
	Created  time.Time `json:"created"`
	Accounts []account `json:"accounts"`
}

type event struct {
	Time    time.Time `json:"time"`
	Plan    string    `json:"plan"`
	ID      string    `json:"id,omitempty"`
	Step    string    `json:"step"`
	Success bool      `json:"success"`
}

type journal struct {
	file *os.File
	plan string
	done map[string]bool
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	cancel()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("runloom-recovery", flag.ContinueOnError)
	const guide = "See tools/runloom-operator/cmd/runloom-recovery/README.md"
	mode := fs.String("mode", "plan", "plan, reset, email or report. "+guide)
	origin := fs.String("url", "", "private Keycloak base URL, including its path")
	token := fs.String("token-file", "", "short-lived Keycloak admin bearer token file")
	state := fs.String("state", "", "private recovery directory (new for plan)")
	confirm := fs.String("confirm", "", "exact plan fingerprint required for reset and email")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *state == "" {
		return errors.New("supply --state")
	}
	if *mode != "report" && (!validURL(*origin) || *token == "") {
		return errors.New("require --token-file and --url using HTTPS or loopback HTTP")
	}
	c := client{
		base:  strings.TrimRight(*origin, "/") + "/admin/realms/runloom",
		token: *token,
		http: &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	if *mode == "plan" {
		return c.prepare(ctx, *state)
	}
	if *mode != "reset" && *mode != "email" && *mode != "report" {
		return errors.New("invalid mode")
	}
	return c.execute(ctx, *state, *mode, *confirm)
}

func (c client) prepare(ctx context.Context, state string) (result error) {
	accounts, err := c.list(ctx)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(plan{c.base, time.Now().UTC(), accounts}, "", "  ")
	if err != nil {
		return err
	}
	if err = os.Mkdir(state, 0o700); err != nil {
		return errors.New("require a new private recovery directory")
	}
	dir, err := os.OpenRoot(state)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, dir.Close()) }()
	if err = dir.WriteFile("plan.json", raw, 0o600); err != nil {
		return err
	}
	j := journal{plan: fingerprint(raw), done: map[string]bool{}}
	j.file, err = dir.OpenFile(
		"audit.jsonl",
		os.O_CREATE|os.O_WRONLY|os.O_EXCL,
		0o600,
	)
	if err != nil {
		return err
	}
	if err = errors.Join(j.record("plan", "", nil), j.file.Close()); err != nil {
		return err
	}
	j.report(accounts)
	return nil
}

func (c client) execute(ctx context.Context, state, mode, confirm string) (result error) {
	dir, err := os.OpenRoot(state)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, dir.Close()) }()
	raw, err := dir.ReadFile("plan.json")
	if err != nil {
		return err
	}
	var p plan
	j := journal{plan: fingerprint(raw), done: map[string]bool{}}
	if json.Unmarshal(raw, &p) != nil || len(p.Accounts) == 0 {
		return errors.New("invalid plan")
	}
	if mode != "report" && (confirm != j.plan || c.base != p.RealmURL) {
		return errors.New("confirm original plan and private URL")
	}
	j.file, err = dir.OpenFile("audit.jsonl", os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, j.file.Close()) }()
	if err = j.load(); err != nil {
		return err
	}
	defer j.report(p.Accounts)
	if mode == "report" || j.done[mode+"/"] {
		return nil
	}
	if mode == "email" && !j.done["reset/"] {
		return errors.New("complete password invalidation first")
	}
	if mode == "reset" && !j.done["logout-start/"] {
		if err = j.record("logout-start", "", c.logout(ctx)); err != nil {
			return err
		}
	}
	failed := false
	for _, a := range p.Accounts {
		if err = ctx.Err(); err != nil {
			return err
		}
		if j.done[mode+"/"+a.ID] ||
			(a.Action != "email" && (mode != "reset" || a.Action != "manual")) {
			continue
		}
		problem := c.change(ctx, a, mode)
		if err = j.record(mode, a.ID, problem); err != nil && !errors.Is(err, problem) {
			return err
		}
		if problem != nil {
			failed = true
			fmt.Fprintln(os.Stderr, problem)
		}
	}
	if mode == "reset" {
		if err = j.record("logout-end", "", c.logout(ctx)); err != nil {
			return err
		}
	}
	if failed {
		return errors.New("incomplete operation, review audit and resume with the same plan")
	}
	return j.record(mode, "", nil)
}
