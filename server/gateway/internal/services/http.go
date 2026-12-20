package services

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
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
	defer telemetry.Close() //nolint:contextcheck // SDK shutdown owns its own flush context.
	handler = telemetry.Wrap(handler)
	s := &http.Server{
		Addr:              config.FromEnv().APIAddress,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	// The gateway's public listener remains available to ingress. Auth probes
	// its private health endpoint with the same transport as other services.
	identity := servicetls.Mounted(config.Value("RUNLOOM_INTERNAL_MTLS_NAME"))
	privateErr := make(chan error, 1)
	if identity.Name != "" {
		health := http.NewServeMux()
		health.Handle("GET /healthz", handler)
		private := &http.Server{
			Addr:              ":8443",
			Handler:           health,
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		defer closeServer(private)
		go func() {
			if err := identity.Serve(private); err != nil && !errors.Is(err, http.ErrServerClosed) {
				privateErr <- err
				closeServer(s)
			}
		}()
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			if err := s.Shutdown(c); err != nil {
				log.Print("gateway shutdown failed")
			}
		case <-done:
		}
	}()
	err = s.ListenAndServe()
	close(done)
	select {
	case e := <-privateErr:
		return e
	default:
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func reply(w http.ResponseWriter, v any, e error) {
	w.Header().Set("Content-Type", "application/json")
	if e != nil {
		w.WriteHeader(503)
		v = map[string]string{"error": "dependent service unavailable"}
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Print("gateway response write failed")
	}
}

func closeServer(server *http.Server) {
	if err := server.Close(); err != nil {
		log.Print("gateway listener close failed")
	}
}
