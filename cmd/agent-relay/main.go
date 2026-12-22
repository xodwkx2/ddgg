package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/xodwkx2/ddgg/internal/auth"
	"github.com/xodwkx2/ddgg/internal/mcpserver"
	"github.com/xodwkx2/ddgg/internal/notify"
	"github.com/xodwkx2/ddgg/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	addr := envOrDefault("LISTEN_ADDR", ":8080")
	peersPath := envOrDefault("PEERS_CONFIG_PATH", "/etc/agent-relay/peers.json")
	dbPath := envOrDefault("DB_PATH", "/data/relay.db")
	defaultTeamsWebhook := os.Getenv("DEFAULT_TEAMS_WEBHOOK_URL")

	registry, err := auth.LoadStaticRegistry(peersPath)
	if err != nil {
		logger.Error("failed to load peers config", "path", peersPath, "error", err)
		os.Exit(1)
	}

	st, err := store.OpenSQLite(dbPath)
	if err != nil {
		logger.Error("failed to open sqlite store", "path", dbPath, "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := st.Close(); err != nil {
			logger.Error("failed to close sqlite store", "error", err)
		}
	}()

	notifier := notify.NewTeamsWebhookNotifier(defaultTeamsWebhook)
	relay := mcpserver.New(registry, st, notifier, logger)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("/mcp", relay.HTTPHandler(registry))

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("agent-relay MCP server starting",
			"addr", addr,
			"db_path", dbPath,
			"peers_path", peersPath,
		)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down agent-relay MCP server")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
