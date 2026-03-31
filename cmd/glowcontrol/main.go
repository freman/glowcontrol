package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sync/errgroup"

	"github.com/fremnet/glowcontrol/internal/chrony"
	"github.com/fremnet/glowcontrol/internal/config"
	"github.com/fremnet/glowcontrol/internal/hardware"
	"github.com/fremnet/glowcontrol/internal/mqtt"
	"github.com/fremnet/glowcontrol/internal/state"
	"github.com/fremnet/glowcontrol/internal/web"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("load config", "error", err)
		os.Exit(1)
	}

	setupLogging(cfg.Logging)

	appstate := state.New()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	hw, err := hardware.New(&cfg.Hardware, appstate)
	if err != nil {
		slog.Error("init hardware", "error", err)
		os.Exit(1)
	}

	defer hw.Close()

	eg, ctx := errgroup.WithContext(ctx)

	eg.Go(func() error {
		return hw.RunTamper(ctx)
	})

	eg.Go(func() error {
		return hw.RunBattery(ctx)
	})

	eg.Go(func() error {
		if !cfg.Chrony.Enabled {
			<-ctx.Done()

			return nil
		}

		return chrony.Run(ctx, cfg.Chrony.PollInterval, appstate)
	})

	mqttClient := mqtt.New(&cfg.MQTT, appstate, hw, cfg.Hardware.PiSugarEnabled, cfg.Chrony.Enabled)
	eg.Go(func() error {
		return mqttClient.Run(ctx)
	})

	webServer := web.New(&cfg.HTTP, appstate, hw, cfg.Hardware.RelayLabels)
	eg.Go(func() error {
		return webServer.Run(ctx)
	})

	if err := eg.Wait(); err != nil {
		slog.Error("subsystem error", "error", err)
		os.Exit(1)
	}
}

func setupLogging(cfg config.Logging) {
	var level slog.LevelVar

	switch cfg.Level {
	case "debug":
		level.Set(slog.LevelDebug)
	case "warn":
		level.Set(slog.LevelWarn)
	case "error":
		level.Set(slog.LevelError)
	default:
		level.Set(slog.LevelInfo)
	}

	opts := &slog.HandlerOptions{Level: &level}

	var handler slog.Handler
	if cfg.Human {
		handler = slog.NewTextHandler(os.Stderr, opts)
	} else {
		handler = slog.NewJSONHandler(os.Stderr, opts)
	}

	slog.SetDefault(slog.New(handler))
}
