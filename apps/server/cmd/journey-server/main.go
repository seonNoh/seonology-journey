package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := loadConfig()
	if err != nil {
		log.Error("invalid configuration", "setting", err.Error())
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg, log, func(p *application.Providers) { configureProviders(cfg, p) }); err != nil {
		log.Error("server stopped", "reason", err.Error())
		os.Exit(1)
	}
}
