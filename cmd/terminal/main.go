package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/api"
	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/desk"
	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/feeds"
	"github.com/shawnwang-cfa/live-prime-risk-terminal/internal/stream"
	"github.com/shawnwang-cfa/live-prime-risk-terminal/web"
)

func main() {
	addr := os.Getenv("TERMINAL_ADDR")
	if addr == "" {
		addr = ":8090"
	}

	pollInterval := 2500 * time.Millisecond
	if raw := os.Getenv("TERMINAL_POLL_INTERVAL"); raw != "" {
		if parsed, err := time.ParseDuration(raw); err == nil && parsed >= 500*time.Millisecond {
			pollInterval = parsed
		}
	}

	agg := feeds.NewAggregator(nil)
	deskEng, err := desk.NewEngine()
	if err != nil {
		log.Fatalf("failed to initialize institutional desk engine: %v", err)
	}
	hub := stream.NewHub()

	uiFS, err := web.FileSystem()
	if err != nil {
		log.Fatalf("failed to mount embedded web workbench: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Warm live feeds synchronously on startup so initial HTTP/SSE paint shows live mainnet telemetry.
	initCtx, cancelInit := context.WithTimeout(ctx, 5*time.Second)
	mkt := agg.Refresh(initCtx)
	cancelInit()
	log.Printf("initial market refresh complete: mode=%s sources=%v xrpl_ledger=%d",
		mkt.Mode, mkt.ActiveSources, mkt.XRPL.LedgerIndex)

	go func() {
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tickCtx, cancel := context.WithTimeout(ctx, 4500*time.Millisecond)
				bundle := agg.Refresh(tickCtx)
				cancel()
				hub.Broadcast(deskEng.Snapshot(bundle))
			}
		}
	}()

	srv := api.NewServer(agg, deskEng, hub, uiFS)
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutCtx)
	}()

	log.Printf("live-prime-risk-terminal listening on http://localhost%s", addr)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("http server error: %v", err)
	}
}
