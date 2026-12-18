package main

import (
	"context"
	"github.com/itsneel/runloom/gateway/internal/certificates"
	"github.com/itsneel/runloom/gateway/internal/config"
	"github.com/itsneel/runloom/gateway/internal/healthcheck"
	"github.com/itsneel/runloom/gateway/internal/rotation"
	"github.com/itsneel/runloom/gateway/internal/services"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "service-token-rotate" {
		if err := rotation.Run(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "mtls-rotate" {
		if err := certificates.Run(os.Args[2:]); err != nil {
			log.Fatal(err)
		}
		return
	}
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
