package rotation

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/itsneel/runloom/runloom-operator/internal/kube"
	"github.com/itsneel/runloom/sdk/go-auth/servicetls"
	"github.com/itsneel/runloom/sdk/go-auth/servicetoken"
)

type fleet struct {
	release, prefix string
	dedicated       bool
	clientTLS       *tls.Config
	pods            func(string) ([]kube.Pod, error)
}

// Contact each pod IP directly. Service load balancing could repeatedly
// hit a healthy replica while another still uses the old token.
func (f fleet) confirm(bundles map[string][]byte) error {
	const component = "app.kubernetes.io/component"
	selector := "app.kubernetes.io/instance=" + f.release + "," + component + " in (auth," +
		"workflows,management,worker,webhook-worker)"
	pods, err := f.pods(selector)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, pod := range pods {
		if pod.Status.Phase == "Succeeded" || pod.Status.Phase == "Failed" {
			continue
		}
		name := pod.Metadata.Labels[component]
		role := name
		if name == "webhook-worker" {
			role = "worker"
		}
		ready := false
		for _, cond := range pod.Status.Conditions {
			if cond.Type == "Ready" && cond.Status == "True" {
				ready = true
			}
		}
		if !ready || pod.Metadata.DeletionTimestamp != nil ||
			net.ParseIP(pod.Status.PodIP) == nil ||
			bundles[role] == nil {
			return fmt.Errorf("rotation blocked: replica %s not ready", pod.Metadata.Name)
		}
		port := "8080"
		if role == "worker" {
			port = "8081"
		}
		if !f.matches(net.JoinHostPort(pod.Status.PodIP, port), role, bundles[role]) {
			return fmt.Errorf(
				"rotation blocked: replica %s has not confirmed credentials",
				pod.Metadata.Name,
			)
		}
		seen[name] = true
	}
	required := servicetoken.Roles[:]
	if f.dedicated {
		required = append(required, "webhook-worker")
	}
	for _, role := range required {
		if !seen[role] {
			return fmt.Errorf("rotation blocked: missing %s replicas", role)
		}
	}
	return nil
}

func (f fleet) matches(addr, role string, bundle []byte) bool {
	tr := &http.Transport{DisableKeepAlives: true}
	scheme := "http"
	if f.clientTLS != nil {
		tr.TLSClientConfig = f.clientTLS.Clone()
		tr.TLSClientConfig.ServerName = f.prefix + "-" + role
		scheme = "https"
	}
	client := http.Client{
		Transport: tr,
		Timeout:   3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequest(http.MethodGet, scheme+"://"+addr+servicetoken.ProbePath, nil)
	if err != nil {
		return false
	}
	var b [32]byte
	rand.Read(b[:])
	nonce := hex.EncodeToString(b[:])
	req.Header.Set("X-Runloom-Challenge", nonce)
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	expected := servicetoken.Proof(sha256.Sum256(bundle), nonce)
	return res.StatusCode == http.StatusNoContent &&
		hmac.Equal([]byte(expected), []byte(res.Header.Get("X-Runloom-Proof")))
}

func Run(action string, args []string) error {
	var f fleet
	p := policy{seedDir: "/var/run/seed"}
	flags := flag.NewFlagSet("tokens "+action, flag.ContinueOnError)
	flags.StringVar(&p.prefix, "prefix", "", "service prefix")
	if action == "bootstrap" {
		flags.StringVar(&p.bootstrap, "mode", "", "install or upgrade (required)")
	}
	flags.StringVar(&f.release, "release", "", "Helm release")
	flags.BoolVar(&f.dedicated, "dedicated", false, "expect webhook worker replicas")
	flags.BoolVar(&p.rotateNow, "rotate-now", false, "start renewal early from stable")
	flags.BoolVar(&p.retireNow, "retire-now", false, "end grace early after verifying adoption")
	mtls := flags.Bool("mtls", false, "verify each service with mutual TLS")
	interval := flags.Int("interval-days", 90, "target rotation interval")
	window := flags.Int("renew-days", 15, "renewal window")
	grace := flags.Int("grace-hours", 24, "minimum overlap after adoption")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if action == "bootstrap" && p.bootstrap != "install" && p.bootstrap != "upgrade" {
		return errors.New("tokens bootstrap requires --mode=install or --mode=upgrade")
	}
	if (p.rotateNow && p.retireNow) || ((p.rotateNow || p.retireNow) && p.bootstrap != "") {
		return errors.New("conflicting rotation actions")
	}
	if flags.NArg() != 0 || p.prefix == "" || f.release == "" ||
		strings.ContainsAny(p.prefix+f.release, " /?#,") ||
		*interval > 36500 ||
		*window < 1 ||
		*interval <= *window ||
		*grace < 1 ||
		*grace >= 24*(*window) {
		return errors.New("invalid service token rotation configuration")
	}
	p.due = time.Duration(*interval-*window) * 24 * time.Hour
	p.grace = time.Duration(*grace) * time.Hour
	k, err := kube.New()
	if err != nil {
		return err
	}
	if *mtls && p.bootstrap == "" {
		const dir = servicetls.Directory + "/"
		pair, err := tls.LoadX509KeyPair(dir+"tls.crt", dir+"tls.key")
		if err != nil {
			return errors.New("missing rotation client identity")
		}
		ca, err := os.ReadFile(dir + "ca.crt")
		roots := x509.NewCertPool()
		if err != nil || !roots.AppendCertsFromPEM(ca) {
			return errors.New("invalid rotation trust bundle")
		}
		f.clientTLS = &tls.Config{
			MinVersion:   tls.VersionTLS13,
			RootCAs:      roots,
			Certificates: []tls.Certificate{pair},
		}
	}
	f.pods = k.Pods
	f.prefix = p.prefix
	p.confirm = f.confirm
	return p.reconcile(k, time.Now().UTC().Truncate(time.Second))
}
