package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/itsneel/runloom/gateway/internal/config"
	"github.com/itsneel/runloom/sdk/go-auth/servicetls"
	observability "github.com/itsneel/runloom/sdk/go-observability"
)

// ErrUnavailable indicates a downstream service could not handle the request.
var ErrUnavailable = errors.New("dependent service unavailable")

// Serve runs the public gateway and optional private health listener until cancellation.
func Serve(ctx context.Context, handler http.Handler) error {
	telemetry, err := observability.Start(
		ctx,
		"gateway",
		config.Value("RUNLOOM_TELEMETRY_ENDPOINT"),
	)
	if err != nil {
		return err
	}
	defer telemetry.Close()
	handler = telemetry.Wrap(handler)
	var servers []*http.Server
	failures := make(chan error, 4)
	start := func(server *http.Server, listen func() error) {
		servers = append(servers, server)
		go func() { failures <- listen() }()
	}
	main := publicServer(config.FromEnv().APIAddress, handler)
	start(main, main.ListenAndServe)
	if host := config.Value("RUNLOOM_CONSUMER_HOST"); host != "" {
		consumer := publicServer(
			":8085",
			consumerOnly(handler, host, config.Value("RUNLOOM_CONSUMER_EXCHANGE") == "true"),
		)
		start(consumer, consumer.ListenAndServe)
	}
	if host := config.Value("RUNLOOM_MCP_STUDIO_HOST"); host != "" {
		studio := publicServer(":8084", privateStudio(handler, host))
		start(studio, studio.ListenAndServe)
	}
	// The gateway's public listener remains available to ingress. Auth probes
	// its private health endpoint with the same transport as other services.
	identity := servicetls.Mounted(config.Value("RUNLOOM_INTERNAL_MTLS_NAME"))

	if identity.Name != "" {
		health := http.NewServeMux()
		health.Handle("GET /healthz", handler)
		private := &http.Server{
			Addr:              ":8443",
			Handler:           health,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		start(private, func() error { return identity.Serve(private) })
	}
	select {
	case <-ctx.Done():
	case err = <-failures:
	}
	drain(ctx, servers...)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Stop accepting new requests on every port before waiting for active calls.
func drain(parent context.Context, servers ...*http.Server) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 20*time.Second)
	defer cancel()
	var group sync.WaitGroup
	for _, server := range servers {
		group.Go(func() {
			if err := server.Shutdown(ctx); err != nil {
				_ = server.Close() //nolint:errcheck // Best effort after the grace period.
			}
		})
	}
	group.Wait()
}

func reply(w http.ResponseWriter, v any, e error) {
	status := http.StatusOK
	if e != nil {
		status = http.StatusServiceUnavailable
		v = map[string]string{"error": "dependent service unavailable"}
	}
	writeResponse(w, status, v)
}

func writeResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) //nolint:errcheck // A failed response write cannot be retried.
}

func publicServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}
