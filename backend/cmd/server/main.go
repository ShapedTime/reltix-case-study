package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/ShapedTime/reltix-case-study/backend/internal/gateway"
)

// Localhost only: /gateway/inbound lets the caller claim to be any tenant.
const addr = "127.0.0.1:8080"

func main() {
	// Each service owns one path prefix and registers its routes relative to it.
	mux := http.NewServeMux()
	mux.Handle("/gateway/", http.StripPrefix("/gateway", gateway.Routes()))

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	slog.Info("starting http server", "addr", addr)
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("http server stopped", "err", err)
		os.Exit(1)
	}
}
