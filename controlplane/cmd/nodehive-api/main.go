// nodehive-api: the control-plane monolith (D8). One Go process: HTTP API,
// scheduler, sweepers, healthz. Alerter is deferred from Sprint 1 (S1.6).
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/scheduler"
	"nodehive/controlplane/internal/server"
	"nodehive/controlplane/internal/store"
	"nodehive/controlplane/internal/sweeper"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dsn := env("NH_DSN", env("DATABASE_URL", ""))
	if dsn == "" {
		log.Fatal("NH_DSN or DATABASE_URL required")
	}
	st, err := store.Open(ctx, dsn)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	if dir := env("NH_MIGRATIONS_DIR", "migrations"); dir != "-" {
		if err := st.Migrate(ctx, dir); err != nil {
			log.Fatalf("migrate: %v", err)
		}
	}

	sched := scheduler.New(st, 15*time.Second)
	swp := sweeper.New(st, 15*time.Second)
	go sched.Run(ctx)
	go swp.Run(ctx)

	mail := &mailer.LogMailer{Path: env("NH_MAIL_FILE", "")}
	h := server.New(server.Config{
		GatewayHost:  env("NH_GATEWAY_HOST", "gw.nodehive.io"),
		BaseURL:      env("NH_BASE_URL", "http://localhost:8080"),
		CookieSecure: env("NH_COOKIE_SECURE", "false") == "true",
	}, st, mail, sched)

	addr := env("NH_ADDR", ":8080")
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()
	log.Printf("nodehive-api listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
