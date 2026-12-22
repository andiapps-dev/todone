// Command testserver starts the real ToDone API against a disposable database
// for the web client's integration tests, and prints ready-made user sessions
// as JSON on stdout. It is a test harness: it is never part of the deployed
// image and refuses to run against a database whose name lacks "test".
//
//	PGHOST=... PGDATABASE=todone_test go run ./cmd/testserver -port 8199 -users sam,kim,lee
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"todone-web-api/internal/api"
	"todone-web-api/internal/attach"
	"todone-web-api/internal/auth"
	"todone-web-api/internal/store"
)

// LocalPassword is the password of the account made with -local. It is a test harness: this is not a secret.
const LocalPassword = "a long test password"

func main() {
	port := flag.Int("port", 8199, "listen port")
	users := flag.String("users", "sam,kim,lee", "comma-separated usernames to create")
	appDir := flag.String("app", "", "directory holding the built PWA to serve at / (static/app)")
	pagesDir := flag.String("pages", "", "directory holding signin.html (static)")
	local := flag.Bool("local", false, "sign people in with a username and password (AUTH_MODE=local), and make the account lena / "+LocalPassword)
	flag.Parse()

	name := os.Getenv("PGDATABASE")
	if !strings.Contains(strings.ToLower(name), "test") {
		fmt.Fprintf(os.Stderr, "refusing to run against %q: PGDATABASE must contain \"test\"\n", name)
		os.Exit(1)
	}
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		os.Getenv("PGHOST"), envOr("PGPORT", "5432"), os.Getenv("PGUSER"), os.Getenv("PGPASSWORD"), name, envOr("PGSSLMODE", "disable"))
	st, err := store.Open(dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "database:", err)
		os.Exit(1)
	}
	defer st.Close()

	// Files on tasks, kept in a folder that is thrown away with the run.
	attDir, err := os.MkdirTemp("", "todone-test-attachments-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(attDir)
	blobs, err := attach.Open(attDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	st.SetAttachments(store.AttachmentSettings{Blobs: blobs, MaxBytes: 25 << 20, MaxPerTask: 5})

	base := fmt.Sprintf("http://127.0.0.1:%d", *port)
	a, err := auth.New(auth.Config{Issuer: "http://127.0.0.1:1", ClientID: "todone", ClientSecret: "x", BaseURL: base, Local: *local}, st)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	srv, err := api.New(st, a, base)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if *local {
		// A server that keeps its own accounts needs one that can sign in; the browser tests of the sign-in page use it.
		if _, err := a.FirstRun(context.Background(), "lena", LocalPassword); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if *pagesDir != "" {
		srv.SetPages(os.DirFS(*pagesDir))
	}
	if *appDir != "" {
		srv.SetApp(os.DirFS(*appDir))
	}

	type sess struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	out := map[string]sess{}
	ctx := context.Background()
	for _, n := range strings.Split(*users, ",") {
		n = strings.TrimSpace(n)
		u, err := st.UpsertUser(ctx, "testserver-"+n, n, strings.ToUpper(n[:1])+n[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		tok, err := st.CreateSession(ctx, u.ID, "testserver", 24*time.Hour)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out[n] = sess{u.ID, tok}
		// One registered "device" each, so the scheduler hook has somewhere to deliver to.
		if err := st.SaveSubscription(ctx, u.ID, endpointPrefix+n, "p256dh-test", "auth-test", "test phone", "testserver"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	hs := &http.Server{Handler: withSchedulerHook(st, srv, srv.Handler()), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGINT, syscall.SIGTERM)
		<-c
		sc, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = hs.Shutdown(sc)
	}()

	// One JSON line on stdout tells the caller the server is ready.
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"base": base, "users": out})
	if err := hs.Serve(ln); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
