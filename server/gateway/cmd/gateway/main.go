package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/itsneel/runloom/gateway/internal/config"
	"github.com/itsneel/runloom/gateway/internal/healthcheck"
	"github.com/itsneel/runloom/gateway/internal/services"
)

func main() {
	if handled, code := healthcheck.Handle(os.Args[1:]); handled {
		os.Exit(code)
	}
	if err := config.Initialize(); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	handler, err := services.NewGateway()
	if err != nil {
		log.Fatal(err)
	}
	log.Print("Runloom gateway listening")
	if err := services.Serve(ctx, handler); err != nil {
		log.Fatal("gateway stopped")
	}
}
