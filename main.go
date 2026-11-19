// Command server runs the ToDone API. (The deployed spike still runs the
// root package until this replaces it.)
package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"todone-web-api/internal/api"
	"todone-web-api/internal/auth"
	"todone-web-api/internal/store"
)

//go:embed static
var staticFS embed.FS

func need(key string) string {
	v := os.Getenv(key)
	if v == "" {
		slog.Error("missing required environment variable", "name", key)
		os.Exit(1)
	}
	return v
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		need("PGHOST"), env("PGPORT", "5432"), need("PGUSER"), need("PGPASSWORD"), need("PGDATABASE"), env("PGSSLMODE", "disable"))
	st, err := store.Open(dsn)
	if err != nil {
		slog.Error("database", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	days, _ := strconv.Atoi(env("SESSION_DAYS", "180"))
	baseURL := need("BASE_URL")
	a, err := auth.New(auth.Config{
		Issuer:       need("OIDC_ISSUER"),
		ClientID:     env("OIDC_CLIENT_ID", "todone"),
		ClientSecret: need("OIDC_CLIENT_SECRET"),
		BaseURL:      baseURL,
		SessionTTL:   time.Duration(days) * 24 * time.Hour,
	}, st)
	if err != nil {
		slog.Error("auth", "err", err)
		os.Exit(1)
	}
	srv, err := api.New(st, a, baseURL)
	if err != nil {
		slog.Error("api", "err", err)
		os.Exit(1)
	}

	pages, _ := fs.Sub(staticFS, "static")
	srv.SetPages(pages)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() { // tidy expired sessions once a day
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := st.PurgeSessions(ctx); err == nil && n > 0 {
					slog.Info("purged expired sessions", "count", n)
				}
			}
		}
	}()

	hs := &http.Server{
		Addr:              env("LISTEN", ":8110"),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No WriteTimeout: event streams are long-lived (each handler manages its own).
	}
	go func() {
		<-ctx.Done()
		sc, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(sc)
	}()
	slog.Info("listening", "addr", hs.Addr, "base", baseURL)
	if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("server", "err", err)
		os.Exit(1)
	}
}
