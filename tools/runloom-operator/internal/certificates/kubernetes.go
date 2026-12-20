package certificates

import (
	"errors"
	"flag"
	"strings"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
)

type secrets struct{ kube.Client }

func (s secrets) read(name string) (secret, error)  { return s.Read(name) }
func (s secrets) patch(name string, v secret) error { return s.Patch(name, v) }

func Run(action string, args []string) error {
	var p policy
	flags := flag.NewFlagSet("certificates "+action, flag.ContinueOnError)
	flags.StringVar(&p.prefix, "prefix", "", "release service prefix")
	flags.IntVar(&p.caDays, "ca-days", 3650, "CA lifetime")
	flags.IntVar(&p.leafDays, "cert-days", 90, "service certificate lifetime")
	flags.IntVar(&p.renewDays, "renew-days", 30, "renewal window")
	rotation := flags.Bool(
		"token-rotation",
		false,
		"issue credential for the service token rotator",
	)
	assistant := flags.Bool("assistant", false, "include assistant")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || p.prefix == "" || strings.ContainsAny(p.prefix, "/?#") {
		return errors.New("invalid rotation parameters")
	}
	p.roles = []string{"api", "auth", "workflows", "management", "worker"}
	if *assistant {
		p.roles = append(p.roles, "assistant")
	}

	if *rotation {
		p.roles = append(p.roles, "rotator")
	}
	k, err := kube.New()
	if err != nil {
		return err
	}
	return p.reconcile(secrets{k}, time.Now().UTC().Truncate(time.Second))
}
