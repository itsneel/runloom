package rotation

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
)

// Status reads only the journal. Never print Secret data or derived identifiers.
func Status(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("tokens status", flag.ContinueOnError)
	prefix := flags.String("prefix", "", "service prefix")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *prefix == "" || strings.ContainsAny(*prefix, " /?#,") {
		return errors.New("invalid service prefix")
	}
	k, err := kube.New()
	if err != nil {
		return err
	}
	return writeStatus(k.Read, *prefix, out)
}

func writeStatus(read func(string) (kube.Secret, error), prefix string, out io.Writer) error {
	obj, err := read(prefix + "-tokens-state")
	if err != nil {
		return err
	}
	var s state
	if json.Unmarshal(obj.Data[journal], &s) != nil {
		return errors.New("missing or invalid service token journal")
	}
	if _, err := s.bundles(); err != nil {
		return err
	}
	line := "phase=" + s.Phase
	if !s.Activated.IsZero() {
		line += " activated=" + s.Activated.UTC().Format(time.RFC3339)
	}
	if !s.GraceUntil.IsZero() {
		line += " graceUntil=" + s.GraceUntil.UTC().Format(time.RFC3339)
	}
	_, err = fmt.Fprintln(out, line)
	return err
}
