package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/config"
	apphttp "github.com/dev-gonzo/saas-bear-lore/core-api/internal/http"
	"github.com/dev-gonzo/saas-bear-lore/core-api/internal/platform/database"
	"github.com/dev-gonzo/saas-bear-lore/core-api/migrations"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	logger := newLogger(cfg.LogLevel)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("database startup check failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := database.ApplyMigrations(ctx, db, migrations.FS); err != nil {
		logger.Error("database migrations failed", "error", err)
		os.Exit(1)
	}

	serviceVerifier := auth.NewServiceVerifier(ctx, cfg.OIDCInternalIssuerURL, cfg.OIDCExternalIssuerURL, cfg.ServiceAZP)
	if len(cfg.ContextualizationSystemKey) < 32 {
		logger.Error("CONTEXTUALIZATION_SYSTEM_KEY must contain at least 32 characters")
		os.Exit(1)
	}
	systemKeyVerifier := auth.NewSystemKeyVerifier(cfg.ContextualizationSystemKey)

	ln, err := net.Listen("tcp", cfg.HTTPAddress())
	if err != nil {
		logger.Error("failed to bind http listener", "error", err)
		os.Exit(1)
	}
	boundAddr := ln.Addr().(*net.TCPAddr)
	actualURL := fmt.Sprintf("http://127.0.0.1:%d", boundAddr.Port)

	server := &http.Server{
		Handler:           apphttp.NewRouter(logger, db, cfg.ServiceName, cfg.Version, serviceVerifier, systemKeyVerifier),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		readyPayload, _ := json.Marshal(map[string]string{
			"service": "core-api",
			"url":     actualURL,
		})
		fmt.Printf("BEAR_LORE_CORE_READY %s\n", readyPayload)
		logger.Info("core api started", "address", boundAddr.String(), "service", cfg.ServiceName, "version", cfg.Version)
		if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server stopped unexpectedly", "error", err)
			cancel()
		}
	}()

	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
}

func newLogger(level string) *slog.Logger {
	var parsed slog.Level
	if err := parsed.UnmarshalText([]byte(level)); err != nil {
		parsed = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parsed}))
}
