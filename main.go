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
	"todone-web-api/internal/envguard"
	"todone-web-api/internal/reminders"
	"todone-web-api/internal/store"
	"todone-web-api/internal/version"
)

//go:embed static
var staticFS embed.FS

//go:embed CHANGELOG.md
var changelog string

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

// handler keeps the dev instance out of search engines (it is reachable from the internet so it can be tried on
// a phone away from home, but it is nobody's to find).
func handler(next http.Handler, dev bool) http.Handler {
	if !dev {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		next.ServeHTTP(w, r)
	})
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	// Which environment this is (the family's real one, or the dev copy) must agree with every setting that ties
	// it to data and people; a manifest copy-and-paste slip stops the server here rather than reaching real data.
	appEnv := os.Getenv("APP_ENV")
	if err := envguard.Check(envguard.Settings{
		Env:         appEnv,
		Database:    need("PGDATABASE"),
		BaseURL:     need("BASE_URL"),
		ClientID:    env("OIDC_CLIENT_ID", "todone"),
		AccessGroup: env("ACCESS_GROUP", "App-ToDone"),
		AdminGroup:  env("ADMIN_GROUP", "App-ToDone-Admin"),
	}); err != nil {
		slog.Error("environment check failed", "err", err)
		os.Exit(1)
	}
	isDev := envguard.IsDev(appEnv)

	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		need("PGHOST"), env("PGPORT", "5432"), need("PGUSER"), need("PGPASSWORD"), need("PGDATABASE"), env("PGSSLMODE", "disable"))
	st, err := store.Open(dsn)
	if err != nil {
		slog.Error("database", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	// The one-off 1.20 tidy-up: everyone's "Look at later" and "Needs review" lists go into their Inbox as categories. It
	// is done here, for everyone at once, so no device has to do it; it is recorded once finished and retried at the next
	// start if it was not.
	if r, err := st.FoldIntoInbox(context.Background()); err != nil {
		slog.Error("fold into inbox", "err", err, "people", r.People, "tasks", r.Tasks, "lists", r.Lists, "failed", r.Failed)
	} else if r.Done {
		slog.Info("fold into inbox", "people", r.People, "tasks", r.Tasks, "lists", r.Lists)
	}

	// 1.30.1: everyone gets an Inbox (it used to appear only after the first capture). Once, for the people who have
	// none; new accounts get theirs when they are created.
	if n, err := st.EnsureInboxes(context.Background()); err != nil {
		slog.Error("ensure inboxes", "err", err, "made", n)
	} else if n > 0 {
		slog.Info("ensure inboxes", "made", n)
	}

	// A read-only look at how everyone's tasks nest, so a change to the nesting rules shows up in the log on the
	// first start after it (and anything odd in real data is noticed rather than assumed away).
	if a, err := st.AuditStructure(context.Background()); err != nil {
		slog.Warn("structure audit failed", "err", err)
	} else if a.Anomalies() > 0 {
		slog.Warn("structure audit found tasks that do not fit the nesting rules", "summary", a.String())
	} else {
		slog.Info("structure audit", "summary", a.String())
	}

	// A sign-in not used for SESSION_DAYS is over; using the app keeps it.
	days, _ := strconv.Atoi(env("SESSION_DAYS", "60"))
	idle := time.Duration(days) * 24 * time.Hour
	if idle <= 0 {
		idle = auth.DefaultSessionTTL
	}
	// An API key does not expire by default: it works until its owner deletes it. Set this to make one that has
	// not been used for that many days stop working (0 = never).
	tokenDays, _ := strconv.Atoi(env("TOKEN_IDLE_DAYS", "0"))
	st.SetTokenIdle(time.Duration(tokenDays) * 24 * time.Hour)
	// A sign-in lasts at most this long however active the person is; then they
	// pass through Authelia again (and their group is re-checked). 0 = no limit,
	// which is what the deployments set: removing someone then takes Revoke.
	maxDays, _ := strconv.Atoi(env("SESSION_MAX_DAYS", "365"))
	st.SetSessionMaxAge(time.Duration(maxDays) * 24 * time.Hour)
	// A long-lived session must not keep admin power as long: it is believed
	// only for this many hours after the sign-in that checked the LDAP group.
	adminHours, _ := strconv.Atoi(env("ADMIN_FRESH_HOURS", "24"))
	st.SetAdminFresh(time.Duration(adminHours) * time.Hour)
	baseURL := need("BASE_URL")
	a, err := auth.New(auth.Config{
		Issuer:       need("OIDC_ISSUER"),
		ClientID:     env("OIDC_CLIENT_ID", "todone"),
		ClientSecret: need("OIDC_CLIENT_SECRET"),
		BaseURL:      baseURL,
		SessionTTL:   idle,
		// Only members of these LDAP groups (through Authelia) may sign in.
		UserGroup:  env("ACCESS_GROUP", "App-ToDone"),
		AdminGroup: env("ADMIN_GROUP", "App-ToDone-Admin"),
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

	srv.SetDev(isDev)
	pages, _ := fs.Sub(staticFS, "static")
	srv.SetPages(pages)
	srv.SetChangelog(changelog)
	// The built PWA (npm run build writes static/app). Absent on a fresh clone;
	// then / redirects to the sign-in check page.
	if appFS, err := fs.Sub(staticFS, "static/app"); err == nil {
		srv.SetApp(appFS)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Web push for reminders. Optional: without VAPID keys everything else works
	// and the in-app reminders view is the only notification.
	if pub, priv := os.Getenv("VAPID_PUBLIC_KEY"), os.Getenv("VAPID_PRIVATE_KEY"); pub != "" && priv != "" {
		snoozeMin, _ := strconv.Atoi(env("REMINDER_SNOOZE_MINUTES", "10"))
		sender := reminders.NewWebPush(pub, priv, env("VAPID_SUBJECT", baseURL))
		srv.SetPush(sender, pub, time.Duration(snoozeMin)*time.Minute)
		health := reminders.NewHealth(time.Now())
		srv.SetReminderHealth(health)
		go (&reminders.Scheduler{Store: st, Sender: sender, SnoozeMinutes: snoozeMin, Health: health}).Run(ctx)
		slog.Info("web push reminders enabled")
	} else {
		slog.Warn("VAPID_PUBLIC_KEY / VAPID_PRIVATE_KEY not set: push reminders are disabled")
	}
	go func() { // once a day: tidy expired sessions, and empty what has been in the Trash too long
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		tidy := func() {
			if n, err := st.PurgeSessions(ctx, idle); err == nil && n > 0 {
				slog.Info("purged expired sessions", "count", n)
			}
			if n, err := st.PurgeTokens(ctx); err == nil && n > 0 {
				slog.Info("removed unused connection codes", "count", n)
			}
			if n, err := st.PurgeHistory(ctx); err != nil {
				slog.Error("purging old task history failed", "err", err)
			} else if n > 0 {
				slog.Info("removed task history older than a year", "count", n)
			}
			if n, err := st.PurgeTrash(ctx); err != nil {
				slog.Error("purging the trash failed", "err", err)
			} else if n > 0 {
				slog.Info("emptied what had been in the trash for over 30 days", "count", n)
			}
		}
		select { // and shortly after start, so a server that is restarted often still gets there
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Minute):
			tidy()
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				tidy()
			}
		}
	}()

	hs := &http.Server{
		Addr:              env("LISTEN", ":8110"),
		Handler:           handler(srv.Handler(), isDev),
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
	slog.Info("listening", "addr", hs.Addr, "base", baseURL, "version", version.Version, "environment", envguard.Name(appEnv))
	if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("server", "err", err)
		os.Exit(1)
	}
}
