package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/ShapedTime/reltix-case-study/backend/internal/agent"
	"github.com/ShapedTime/reltix-case-study/backend/internal/config"
	"github.com/ShapedTime/reltix-case-study/backend/internal/gateway"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inbox"
	"github.com/ShapedTime/reltix-case-study/backend/internal/inquiry"
	"github.com/ShapedTime/reltix-case-study/backend/internal/llm"
	"github.com/ShapedTime/reltix-case-study/backend/internal/orchestrator"
	"github.com/ShapedTime/reltix-case-study/backend/internal/router"
)

func main() {
	// Relative to backend/, where the server is run from.
	cfg, err := config.Load("config.yml")
	if err != nil {
		slog.Error("load config", "err", err)
		os.Exit(1)
	}

	inquirySvc, err := inquiry.New(context.Background(), cfg.Inquiry)
	if err != nil {
		slog.Error("start inquiry service", "err", err)
		os.Exit(1)
	}

	llmClient, err := llm.New(cfg.LLM)
	if err != nil {
		slog.Error("start llm client", "err", err)
		os.Exit(1)
	}

	agentSvc, err := agent.New(cfg.Agent, llmClient)
	if err != nil {
		slog.Error("start agent service", "err", err)
		os.Exit(1)
	}
	_ = agentSvc // TODO: pass to orchestrator.New once it runs the flow

	orchestratorSvc := orchestrator.New()

	gw := gateway.New(cfg.Gateway, inquirySvc.ExternalPlatformStub, orchestratorSvc)
	inboxSvc := inbox.New(cfg.Inbox, inquirySvc.ExternalPlatformStub, inquirySvc)

	go gw.Poll(context.Background())

	mux := http.NewServeMux()
	gw.RegisterRoutes(router.NewGroup(mux, "/gateway"))
	inboxSvc.RegisterRoutes(router.NewGroup(mux, "/inbox"))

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
