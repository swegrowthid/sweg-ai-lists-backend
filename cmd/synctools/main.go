package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/swegrowthid/sweg-ai-lists-backend/internal/platform/config"
	"github.com/swegrowthid/sweg-ai-lists-backend/internal/platform/db"
	"github.com/swegrowthid/sweg-ai-lists-backend/internal/platform/logger"
	"github.com/swegrowthid/sweg-ai-lists-backend/internal/tools"
)

const syncTimeout = 2 * time.Minute

func main() {
	sourceFlag := flag.String("source", "", "markdown source override: raw URL base or local directory")
	flag.Parse()

	cfg := config.Load()
	log := logger.New(cfg.Service, cfg.Env, cfg.Version, cfg.LogLevel)
	slog.SetDefault(log)

	source := strings.TrimSpace(*sourceFlag)
	if source == "" {
		source = cfg.ToolsSource
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ctx, cancel := context.WithTimeout(sigCtx, syncTimeout)
	defer cancel()

	pool, err := db.Open(ctx, cfg.DBURL)
	if err != nil {
		log.Error("db connect failed", "error", err)
		os.Exit(1)
	}
	defer func() { _ = pool.Close() }()

	store := tools.NewPostgresStore(pool.DB)
	svc := tools.NewServiceWithSource(store, nil, source)

	res, err := svc.Sync(ctx)
	if err != nil {
		log.Error("tools sync failed", "source", source, "error", err)
		os.Exit(1)
	}

	log.Info("tools sync ok",
		"total", res.Total,
		"inserted", res.Inserted,
		"updated", res.Updated,
		"deleted", res.Deleted,
		"unchanged", res.Unchanged,
	)
}
