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

	"github.com/dev-gonzo/saas-bear-lore/bff/internal/auth"
	"github.com/dev-gonzo/saas-bear-lore/bff/internal/config"
	apphttp "github.com/dev-gonzo/saas-bear-lore/bff/internal/http"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel()}))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	authManager, err := auth.New(ctx, cfg)
	if err != nil {
		logger.Error("authentication startup check failed", "error", err)
		os.Exit(1)
	}
	defer authManager.Close()

	ln, err := net.Listen("tcp", cfg.HTTPAddress())
	if err != nil {
		logger.Error("failed to bind http listener", "error", err)
		os.Exit(1)
	}
	boundAddr := ln.Addr().(*net.TCPAddr)
	actualURL := fmt.Sprintf("http://127.0.0.1:%d", boundAddr.Port)

	server := &http.Server{
		Handler:           apphttp.NewRouter(logger, cfg, authManager),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		readyPayload, _ := json.Marshal(map[string]string{
			"service": "bff",
			"url":     actualURL,
		})
		fmt.Printf("BEAR_LORE_BFF_READY %s\n", readyPayload)
		logger.Info("bff started", "address", boundAddr.String())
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
