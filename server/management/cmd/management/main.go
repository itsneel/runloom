package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/itsneel/runloom/management/internal/config"
	"github.com/itsneel/runloom/management/internal/healthcheck"
	"github.com/itsneel/runloom/management/internal/services"
	"github.com/itsneel/runloom/sdk/go-auth/servicetls"
)

func main() {
	if handled, code := servicetls.Probe(os.Args[1:]); handled {
		os.Exit(code)
	}
	if handled, code := healthcheck.Handle(os.Args[1:]); handled {
		os.Exit(code)
	}
	if err := config.Initialize(); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runtime, err := services.NewRuntime(ctx, "management")
	if err != nil {
		log.Fatal(err)
	}
	defer runtime.Close()
	log.Print("Runloom management service listening")
	if err := services.Serve(ctx, runtime.Handler); err != nil {
		log.Fatal("HTTP service stopped")
	}
}
