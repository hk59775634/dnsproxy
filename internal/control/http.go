package control

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"dnsproxy/internal/fakeip"
)

// HTTPServer exposes read-only mapping inspection for VPN integration.
type HTTPServer struct {
	Addr   string
	Pool   *fakeip.Pool
	Logger *slog.Logger
	srv    *http.Server
}

func (h *HTTPServer) routes() *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok\n"))
	})
	m.HandleFunc("/api/v1/mappings", func(w http.ResponseWriter, _ *http.Request) {
		if h.Pool == nil {
			http.Error(w, "pool disabled", http.StatusServiceUnavailable)
			return
		}
		list := h.Pool.Snapshot()
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(list); err != nil {
			h.Logger.Debug("encode mappings", "err", err)
		}
	})
	return m
}

// Start runs the HTTP server in the background.
func (h *HTTPServer) Start() error {
	if h.Logger == nil {
		h.Logger = slog.Default()
	}
	h.srv = &http.Server{
		Addr:              h.Addr,
		Handler:           h.routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := h.srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			h.Logger.Error("control http", "err", err)
		}
	}()
	return nil
}

// Stop shuts down the control server.
func (h *HTTPServer) Stop() error {
	if h.srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return h.srv.Shutdown(ctx)
}
