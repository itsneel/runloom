package services

import (
	"context"
	"encoding/json"
	"errors"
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
	defer telemetry.Close()
	handler = telemetry.Wrap(handler)
	s := publicServer(config.FromEnv().APIAddress, handler)
	privateErr := make(chan error, 2)
	if host := config.Value("RUNLOOM_MCP_STUDIO_HOST"); host != "" {
		private, err := privateStudio(handler, host, config.Value("RUNLOOM_MCP_TRUSTED_PROXIES"))
		if err != nil {
			return err
		}
		studio := publicServer(":8084", private)
		defer studio.Close() //nolint:errcheck // Best-effort cleanup on gateway shutdown.
		go func() {
			if err := studio.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				privateErr <- err
				_ = s.Close() //nolint:errcheck // Preserve the original listen error.
			}
		}()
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
		defer private.Close()
		go func() {
			if err := identity.Serve(private); err != nil && !errors.Is(err, http.ErrServerClosed) {
				privateErr <- err
				_ = s.Close()
			}
		}()
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_ = s.Shutdown(c)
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
