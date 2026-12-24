// Command server runs the ToDone API. (The deployed spike still runs the
// root package until this replaces it.)
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"todone-web-api/internal/api"
	"todone-web-api/internal/attach"
	"todone-web-api/internal/auth"
	"todone-web-api/internal/envguard"
	"todone-web-api/internal/mealie"
	"todone-web-api/internal/reminders"
	"todone-web-api/internal/store"
	"todone-web-api/internal/version"
)

//go:embed static
var staticFS embed.FS

//go:embed CHANGELOG.md
var changelog string

// healthcheck asks this server's own /healthz and returns the process exit status.
func healthcheck(listen string) int {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	c := http.Client{Timeout: 3 * time.Second}
	res, err := c.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return 1
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// pushKeys is the server's own Web Push keypair, made on first use and kept in the database.
func pushKeys(ctx context.Context, st *store.Store) (pub, priv string, err error) {
	if priv, err = st.ServerSecret(ctx, "vapid", func() (string, error) {
		p, u, err := webpush.GenerateVAPIDKeys()
		return p + " " + u, err
	}); err != nil {
		return "", "", err
	}
	priv, pub, _ = strings.Cut(priv, " ")
	return pub, priv, nil
}

func need(key string) string {
	v := os.Getenv(key)
	if v == "" {
		slog.Error("missing required environment variable", "name", key)
		os.Exit(1)
	}
	return v
}

// The groups, in the identity provider, whose members may sign in and may administer, unless ACCESS_GROUP and ADMIN_GROUP
// say otherwise. Only used with AUTH_MODE=oidc.
const (
	defaultAccessGroup = "todone"
	defaultAdminGroup  = "todone-admin"
)

// firstRunIsFatal is whether the first-run setup failed in a way that should stop the server. A name already taken by an
// account that signs in another way should not: the server would restart into the same message for ever.
func firstRunIsFatal(err error) bool { return err != nil && !errors.Is(err, auth.ErrAdminNameTaken) }

func env(key, def string) string { return envFrom(os.Getenv, key, def) }

// envFrom is env over any source of settings, so the rules for them can be tested without touching the process.
func envFrom(get func(string) string, key, def string) string {
	if v := get(key); v != "" {
		return v
	}
	return def
}

// groupSettings are the two identity-provider groups: who may sign in, and who may administer.
func groupSettings(get func(string) string) (access, admin string) {
	return envFrom(get, "ACCESS_GROUP", defaultAccessGroup), envFrom(get, "ADMIN_GROUP", defaultAdminGroup)
}

// defaultAttachmentsDir is where files on tasks are kept unless ATTACHMENTS_DIR says otherwise: the folder an image's
// volume is mounted at.
const defaultAttachmentsDir = "/data/attachments"

// attachmentSettings reads where files on tasks are kept and their limits: ATTACHMENTS_DIR (a volume or a PVC),
// ATTACHMENT_MAX_MB (25) and ATTACHMENT_MAX_PER_TASK (5). With ATTACHMENTS=off, or with no ATTACHMENTS_DIR when the
// default folder cannot be written to (a server with no volume), attachments are simply off and note says so, so an
// existing install keeps starting. A folder that was asked for and cannot be used is an error.
// mealieSettings connects to a Mealie when MEALIE_URL and MEALIE_TOKEN are both given (the token is a Mealie user's API
// token, from that user's profile). With neither, the feature is simply off; with only one, that is a mistake worth stopping for.
func mealieSettings(get func(string) string) (*mealie.Client, error) {
	url, token := get("MEALIE_URL"), get("MEALIE_TOKEN")
	if url == "" && token == "" {
		return nil, nil
	}
	if url == "" || token == "" {
		return nil, errors.New("MEALIE_URL and MEALIE_TOKEN go together: set both, or neither")
	}
	return mealie.New(url, token)
}

func attachmentSettings(get func(string) string) (settings store.AttachmentSettings, note string, err error) {
	if get("ATTACHMENTS") == "off" {
		return settings, "attachments are switched off (ATTACHMENTS=off)", nil
	}
	maxMB, err := strconv.Atoi(envFrom(get, "ATTACHMENT_MAX_MB", "25"))
	if err != nil || maxMB < 1 || maxMB > 2048 {
		return settings, "", errors.New("ATTACHMENT_MAX_MB must be a number of megabytes from 1 to 2048")
	}
	perTask, err := strconv.Atoi(envFrom(get, "ATTACHMENT_MAX_PER_TASK", "5"))
	if err != nil || perTask < 1 || perTask > 100 {
		return settings, "", errors.New("ATTACHMENT_MAX_PER_TASK must be a number from 1 to 100")
	}
	dir := get("ATTACHMENTS_DIR")
	asked := dir != ""
	if !asked {
		dir = defaultAttachmentsDir
	}
	blobs, err := attach.Open(dir)
	if err != nil {
		if asked {
			return settings, "", fmt.Errorf("ATTACHMENTS_DIR: %w", err)
		}
		return settings, fmt.Sprintf("attachments are off: %s cannot be used (mount a volume there, or set ATTACHMENTS_DIR)", dir), nil
	}
	return store.AttachmentSettings{Blobs: blobs, MaxBytes: int64(maxMB) << 20, MaxPerTask: perTask}, "", nil
}

// authConfig reads how people sign in from the settings: AUTH_MODE (oidc unless it says local) and what each mode needs.
func authConfig(get func(string) string, baseURL string, idle time.Duration) (auth.Config, error) {
	cfg := auth.Config{BaseURL: baseURL, SessionTTL: idle}
	switch mode := envFrom(get, "AUTH_MODE", "oidc"); mode {
	case "local":
		// ToDone keeps the accounts itself. Admin power is a flag an admin sets, not a group checked at sign-in, so
		// it does not lapse and need an identity provider to be confirmed again.
		cfg.Local = true
		cfg.AllowSignup = envFrom(get, "ALLOW_SIGNUP", "false") == "true"
		cfg.TrustProxy = envFrom(get, "TRUST_PROXY", "false") == "true"
	case "oidc":
		cfg.Issuer = get("OIDC_ISSUER")
		cfg.ClientID = envFrom(get, "OIDC_CLIENT_ID", "todone")
		cfg.ClientSecret = get("OIDC_CLIENT_SECRET")
		if cfg.Issuer == "" || cfg.ClientSecret == "" {
			return cfg, fmt.Errorf("AUTH_MODE=oidc needs OIDC_ISSUER and OIDC_CLIENT_SECRET")
		}
		// Only members of these groups, as the identity provider reports them, may sign in.
		cfg.UserGroup, cfg.AdminGroup = groupSettings(get)
	default:
		return cfg, fmt.Errorf("AUTH_MODE must be local or oidc, got %q", mode)
	}
	return cfg, nil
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
	// "app healthcheck": for the container's HEALTHCHECK, since the image has no shell or curl.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(env("LISTEN", ":8110")))
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	// Which environment this is (the family's real one, or the dev copy) must agree with every setting that ties
	// it to data and people; a manifest copy-and-paste slip stops the server here rather than reaching real data.
	appEnv := os.Getenv("APP_ENV")
	// The other environment's values, to compare against: production's for a dev instance, dev's for production.
	otherEnv := "DEV"
	if envguard.IsDev(appEnv) {
		otherEnv = "PROD"
	}
	accessGroup, adminGroup := groupSettings(os.Getenv)
	if err := envguard.Check(envguard.Settings{
		Env:         appEnv,
		Database:    need("PGDATABASE"),
		BaseURL:     need("BASE_URL"),
		ClientID:    env("OIDC_CLIENT_ID", "todone"),
		AccessGroup: accessGroup,
		AdminGroup:  adminGroup,
		Other: envguard.Other{
			BaseURL:     os.Getenv("ENVGUARD_" + otherEnv + "_BASE_URL"),
			ClientID:    os.Getenv("ENVGUARD_" + otherEnv + "_CLIENT_ID"),
			AccessGroup: os.Getenv("ENVGUARD_" + otherEnv + "_ACCESS_GROUP"),
			AdminGroup:  os.Getenv("ENVGUARD_" + otherEnv + "_ADMIN_GROUP"),
		},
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

	// 1.35.0: a reminder now means "whoever has this task"; the ones set before that on tasks already given to someone
	// else are pointed at that person, once, for everyone. Retried at the next start if it did not finish.
	if r, err := st.RemindersFollowAssignee(context.Background()); err != nil {
		slog.Error("reminders follow assignee", "err", err, "found", r.Found, "changed", r.Changed, "failed", r.Failed)
	} else if r.Done {
		slog.Info("reminders follow assignee", "found", r.Found, "changed", r.Changed)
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
	// pass through the identity provider again (and their group is re-checked). 0 = no limit,
	// which is what the deployments set: removing someone then takes Revoke.
	maxDays, _ := strconv.Atoi(env("SESSION_MAX_DAYS", "365"))
	st.SetSessionMaxAge(time.Duration(maxDays) * 24 * time.Hour)
	// A long-lived session must not keep admin power as long: it is believed
	// only for this many hours after the sign-in that checked the group.
	adminHours, _ := strconv.Atoi(env("ADMIN_FRESH_HOURS", "24"))
	st.SetAdminFresh(time.Duration(adminHours) * time.Hour)
	attSettings, attNote, err := attachmentSettings(os.Getenv)
	if err != nil {
		slog.Error("settings", "err", err)
		os.Exit(1)
	}
	st.SetAttachments(attSettings)
	if attSettings.Blobs != nil {
		slog.Info("attachments on", "dir", attSettings.Blobs.Dir(), "max_mb", attSettings.MaxBytes>>20, "per_task", attSettings.MaxPerTask)
	} else {
		slog.Warn(attNote)
	}
	baseURL := need("BASE_URL")
	cfg, err := authConfig(os.Getenv, baseURL, idle)
	if err != nil {
		slog.Error("settings", "err", err)
		os.Exit(1)
	}
	if cfg.Local {
		st.SetAdminFresh(0)
	}
	a, err := auth.New(cfg, st)
	if err != nil {
		slog.Error("auth", "err", err)
		os.Exit(1)
	}
	// A new local server has nobody who can sign in: make the first admin, from ADMIN_USER and ADMIN_PASSWORD if they
	// are set, otherwise with a one-time link written to the log. It does nothing once an admin exists.
	link, err := a.FirstRun(context.Background(), os.Getenv("ADMIN_USER"), os.Getenv("ADMIN_PASSWORD"))
	switch {
	case !firstRunIsFatal(err) && err != nil:
		// Exiting would only restart the server into the same message for ever, and keep everyone out of the sign-in page
		// as well. Stay up, say what to change, and let the people who can still sign in carry on.
		slog.Error("first-run setup skipped: no admin account was made", "err", err)
	case firstRunIsFatal(err):
		slog.Error("first-run setup", "err", err)
		os.Exit(1)
	case link != "":
		slog.Warn("SETUP: open this link once, within 7 days, to choose the admin password", "link", link)
	}
	srv, err := api.New(st, a, baseURL)
	if err != nil {
		slog.Error("api", "err", err)
		os.Exit(1)
	}

	srv.SetDev(isDev)
	mc, err := mealieSettings(os.Getenv)
	if err != nil {
		slog.Error("settings", "err", err)
		os.Exit(1)
	}
	if mc != nil {
		slog.Info("mealie import on", "url", os.Getenv("MEALIE_URL"))
	}
	srv.SetMealie(mc)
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
	pub, priv := os.Getenv("VAPID_PUBLIC_KEY"), os.Getenv("VAPID_PRIVATE_KEY")
	if pub == "" && priv == "" && os.Getenv("VAPID_AUTO") == "true" {
		// A self-hosted install: make the push identity once, keep it in the database, and use it from then on.
		// (Every device's subscription is bound to it, so it must never change.)
		var err error
		if pub, priv, err = pushKeys(ctx, st); err != nil {
			slog.Error("push keys", "err", err)
			os.Exit(1)
		}
	}
	if pub != "" && priv != "" {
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
			if n, bytes, err := st.SweepAttachments(ctx); err != nil {
				slog.Error("sweeping attachment files failed", "err", err)
			} else if n > 0 {
				slog.Info("removed attachment files nothing uses any more", "files", n, "bytes", bytes)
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
