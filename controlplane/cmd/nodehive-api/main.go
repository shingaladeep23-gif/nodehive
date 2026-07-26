// nodehive-api: the control-plane monolith (D8). One Go process: HTTP API,
// scheduler, sweepers, alerter, healthz.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"nodehive/controlplane/internal/alerter"
	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/metering"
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

	var mail mailer.Mailer
	if host := env("NH_SMTP_HOST", ""); host != "" {
		mail = &mailer.SMTPMailer{
			Addr:     host,
			Username: env("NH_SMTP_USER", ""),
			Password: env("NH_SMTP_PASS", ""),
			From:     env("NH_MAIL_FROM", "NodeHive <no-reply@nodehive.io>"),
			AlertTo:  env("NH_ALERT_TO", "hello@nodehive.io"),
		}
		log.Printf("mailer: SMTP via %s", host)
	} else {
		mail = &mailer.LogMailer{Path: env("NH_MAIL_FILE", "")}
		log.Printf("mailer: log (NH_SMTP_HOST unset)")
	}

	sched := scheduler.New(st, 15*time.Second)
	// NH_DATA_DISK_GB attaches a per-VM encrypted data volume (renter holds the
	// LUKS passphrase; see design/execution/marketplace-security-resilience.md).
	// Default ON at 100 GB since Track S 2.5 (Δ2); set 0 to disable fleet-wide.
	if n, err := strconv.Atoi(env("NH_DATA_DISK_GB", "100")); err == nil && n > 0 {
		sched.DataDiskGB = n
	}
	swp := sweeper.New(st, 15*time.Second)
	// NH_RESUME_AFTER_S > 0 enables Track S #4 resume orchestration: RUNNING
	// instances on a host silent longer than this are re-placed on a compatible
	// host (design/execution/track-s-checkpoint-resume.md). Suggested: 300.
	// 0 (default) keeps the pre-feature behavior.
	if n, err := strconv.Atoi(env("NH_RESUME_AFTER_S", "0")); err == nil && n > 0 {
		swp.ResumeAfter = time.Duration(n) * time.Second
		swp.Mail = mail
	}
	go sched.Run(ctx)
	go swp.Run(ctx)
	// NH_BILLING_SHADOW=1 runs the Phase 4.1 metering job (computes weekly
	// usage_lines from the events ledger; charges NOTHING). Default off.
	if env("NH_BILLING_SHADOW", "") == "1" {
		go metering.New(st, time.Hour).Run(ctx)
		log.Printf("metering: shadow-billing job on (hourly)")
	}
	alrt := alerter.New(st, mail, 60*time.Second, env("NH_HEALTHCHECK_URL", ""))
	go alrt.Run(ctx)

	authRate, _ := strconv.Atoi(env("NH_AUTH_RATE_PER_MIN", "0"))
	h := server.New(server.Config{
		GatewayHost:    env("NH_GATEWAY_HOST", "gw.nodehive.io"),
		BaseURL:        env("NH_BASE_URL", "http://localhost:8080"),
		CookieSecure:   env("NH_COOKIE_SECURE", "false") == "true",
		AuthRatePerMin: authRate,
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
