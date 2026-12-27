// Command runloom-operator runs credential Jobs and administrative recovery commands.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/itsneel/runloom/runloom-operator/internal/certificates"
	"github.com/itsneel/runloom/runloom-operator/internal/recovery"
	"github.com/itsneel/runloom/runloom-operator/internal/rotation"
	"github.com/itsneel/runloom/runloom-operator/internal/vault"
)

const usage = `Usage:
  runloom-operator recovery run --rotate-encryption --reset-passwords [--send-email]
  runloom-operator recovery status --state DIR
  runloom-operator vault rotate --namespace NS --state DIR --guard FILE --chart PATH
  runloom-operator users reset-passwords --all --url URL --token-file FILE --state DIR
  Recovery defaults to planning. Apply with --apply --confirm PLAN. See operator README.
  runloom-operator vault prepare --vault FILE (--derived | --keyring FILE) --out NEW_DIR
  runloom-operator vault rotate-external (Helm rotation Job only)
  runloom-operator vault migrate --mode check|apply|verify --driver DRIVER --database DB [flags]
  runloom-operator certificates bootstrap|rotate --prefix NAME [flags]
  runloom-operator tokens bootstrap --mode install|upgrade --prefix NAME --release NAME [flags]
  runloom-operator tokens rotate --prefix NAME --release NAME [flags]
  runloom-operator tokens status --prefix NAME

Run certificates and tokens in the target namespace with their Job identity`

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println(usage)
		return nil
	}
	if len(args) >= 2 {
		if args[0] == "recovery" || args[0] == "users" ||
			(args[0] == "vault" && args[1] == "rotate") {
			return recovery.Run(args)
		}
		switch args[1] {
		case "migrate", "rotate-external":
			if args[0] == "vault" {
				ctx, stop := signal.NotifyContext(
					context.Background(),
					os.Interrupt,
					syscall.SIGTERM,
				)
				defer stop()
				if args[1] == "rotate-external" {
					return vault.RotateExternal(ctx, args[2:])
				}
				return vault.Migrate(ctx, args[2:])
			}
		case "prepare":
			if args[0] == "vault" {
				return vault.Run(args[2:])
			}
		case "bootstrap", "rotate":
			switch args[0] {
			case "certificates":
				// Both jobs reconcile the same identities and preserve valid certificates.
				return certificates.Run(args[1], args[2:])
			case "tokens":
				return rotation.Run(args[1], args[2:])
			}
		case "status":
			if args[0] == "tokens" {
				return rotation.Status(args[2:], os.Stdout)
			}
		}
	}
	return errors.New("invalid operator arguments, see runloom-operator --help")
}
