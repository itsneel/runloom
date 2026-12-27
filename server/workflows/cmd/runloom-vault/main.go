// Command runloom-vault migrates a quiescent Workflows database. It serves no network endpoint.
package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func key(path string) (cipher.AEAD, []byte, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- explicit local operator input
	if err != nil || len(raw) != 32 {
		return nil, nil, errors.New("expected raw 32-byte vault key file")
	}
	b, err := aes.NewCipher(raw)
	if err != nil {
		return nil, nil, err
	}
	a, err := cipher.NewGCM(b)
	return a, raw, err
}

func run(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("runloom-vault", flag.ContinueOnError)
	mode := f.String("mode", "check", "check, apply or verify")
	old := f.String("old", "", "old key file")
	next := f.String("new", "", "new key file")
	urlFile := f.String("url-file", "", "Workflows database URL file")
	driver := f.String("driver", "", "postgres or mongodb")
	name := f.String("database", "", "expected database name")
	confirm := f.String("confirm-offline", "", "repeat the database name after stopping writers")
	if err := f.Parse(args); err != nil {
		return err
	}
	if !slices.Contains([]string{"check", "verify", "apply"}, *mode) {
		return errors.New("invalid mode")
	}
	if f.NArg() != 0 || *name == "" || (*mode == "apply" && *confirm != *name) {
		return errors.New("database name required, apply requires matching --confirm-offline")
	}
	first, a, err := key(*old)
	if err != nil {
		return err
	}
	defer clear(a)
	second, b, err := key(*next)
	if err != nil {
		return err
	}
	defer clear(b)
	if bytes.Equal(a, b) {
		return errors.New("identical vault keys")
	}
	raw, err := os.ReadFile(*urlFile)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("missing database URL file")
	}
	defer clear(raw)
	db := database{*driver, strings.TrimSpace(string(raw)), *name}
	r := rotation{first, second, db.scan}
	n, err := r.run(ctx, *mode)
	fmt.Printf(
		"mode=%s checked=%d remaining=%d success=%t\n",
		*mode,
		n.Total,
		n.Pending,
		err == nil,
	)
	return err
}
