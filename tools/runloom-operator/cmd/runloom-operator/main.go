// Command runloom-operator performs one bounded task per Helm Job.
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
	"github.com/itsneel/runloom/runloom-operator/internal/rotation"
	"github.com/itsneel/runloom/runloom-operator/internal/vault"
)

const usage = `Usage:
  runloom-operator vault prepare --vault FILE (--derived | --keyring FILE) --out NEW_DIR
  runloom-operator vault migrate --mode check|apply|verify --driver DRIVER --database DB [flags]
  runloom-operator certificates bootstrap|rotate --prefix NAME [flags]
  runloom-operator tokens bootstrap --mode install|upgrade --prefix NAME --release NAME [flags]
  runloom-operator tokens rotate --prefix NAME --release NAME [flags]
  runloom-operator tokens status --prefix NAME

Run certificates and tokens in the target namespace with their Job identity.`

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
		switch args[1] {
		case "migrate":
			if args[0] == "vault" {
				ctx, stop := signal.NotifyContext(
					context.Background(),
					os.Interrupt,
					syscall.SIGTERM,
				)
				defer stop()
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
	return errors.New(usage)
}
