package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/migrateaws"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := migrateaws.Run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
