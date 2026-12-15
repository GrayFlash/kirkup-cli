package cmd

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/spf13/cobra"

	"github.com/GrayFlash/kirkup-cli/agent"
	"github.com/GrayFlash/kirkup-cli/collector"
	"github.com/GrayFlash/kirkup-cli/receiver/otlp"
)

var serveCmd = &cobra.Command{
	Use:    "serve",
	Short:  "Run the collector in the foreground (used internally by start)",
	Hidden: true,
	RunE:   runServe,
}

func init() {
	rootCmd.AddCommand(serveCmd)
}

func runServe(_ *cobra.Command, _ []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	s, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()

	registry := agent.DefaultRegistry()

	level := slog.LevelInfo
	if cfg.Daemon.LogLevel == "debug" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	c := collector.New(registry, s, cfg, log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if cfg.Receivers.OTLP.Enabled {
		srv := otlp.NewServer(cfg.Receivers.OTLP.Listen, c, log)
		go func() {
			log.Info("otlp receiver listening", "addr", srv.Addr())
			if err := srv.ListenAndServe(); err != nil {
				log.Error("otlp receiver", "err", err)
			}
		}()
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
		}()
	}

	return c.Start(ctx)
}
