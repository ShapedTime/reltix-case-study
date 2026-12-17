package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/ShapedTime/reltix-case-study/backend/internal/config"
	"github.com/ShapedTime/reltix-case-study/backend/internal/gateway"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

func main() {
	// Relative to backend/, where the server is run from.
	cfg, err := config.Load("config.yml")
	if err != nil {
		slog.Error("load config", "err", err)
		os.Exit(1)
	}

	// TODO: pass the service to the orchestrator and the inbox.
	if _, err := inquiry.New(context.Background(), cfg.Inquiry); err != nil {
		slog.Error("start inquiry service", "err", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()

	gw := gateway.New(cfg.Gateway)
	gw.RegisterRoutes(router.NewGroup(mux, "/gateway"))

	srv := &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	slog.Info("starting http server", "addr", cfg.HTTP.Addr, "env", cfg.Env)
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("http server stopped", "err", err)
		os.Exit(1)
	}
}
