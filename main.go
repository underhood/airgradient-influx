package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"airgradient_influx/internal/collector"
	"airgradient_influx/internal/config"
)

func main() {
	logOnly := flag.Bool("log-only", false, "poll devices and log readings instead of writing to InfluxDB")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{}))

	if err := config.LoadDotEnv(".env"); err != nil {
		logger.Error("failed to load .env", "error", err)
		os.Exit(1)
	}

	cfg, err := config.LoadFromEnv(!*logOnly)
	if err != nil {
		logger.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	service, err := collector.New(cfg, logger, collector.Options{LogOnly: *logOnly})
	if err != nil {
		logger.Error("failed to initialize collector", "error", err)
		os.Exit(1)
	}
	defer service.Close()

	logger.Info("starting collector",
		"device_count", len(cfg.DeviceURLs),
		"log_only", *logOnly,
		"poll_interval", cfg.PollInterval,
		"http_timeout", cfg.HTTPTimeout,
		"measurement", cfg.InfluxMeasurement,
	)

	if err := service.Run(ctx); err != nil {
		logger.Error("collector stopped with error", "error", err)
		os.Exit(1)
	}

	if *logOnly {
		for _, stats := range service.StatsSnapshot() {
			logger.Info("log-only summary",
				"device_url", stats.DeviceURL,
				"attempts", stats.Attempts,
				"successes", stats.Successes,
				"timeouts", stats.Timeouts,
				"errors", stats.Errors,
				"avg_response", stats.AverageResponse,
				"min_response", stats.MinResponse,
				"max_response", stats.MaxResponse,
				"last_error", stats.LastError,
			)
		}
	}

	logger.Info("collector stopped")
}
