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
	"strings"
	"syscall"
	"time"

	"nodehive/controlplane/internal/alerter"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/metering"
	"nodehive/controlplane/internal/payments"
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
	// NH_BILLING_SHADOW=1 runs the Phase 4.1 metering job: computes weekly
	// usage_lines from the events ledger and materializes invoices. It also
	// APPLIES prepaid credit — RunInvoices writes a debit row to
	// account_credits when an invoice consumes balance (BILL-1) — so this job
	// mutates the money ledger. No card is ever charged and no payout is ever
	// disbursed here; "charges nothing" only ever meant that. Default off.
	if env("NH_BILLING_SHADOW", "") == "1" {
		go metering.New(st, time.Hour).Run(ctx)
		log.Printf("metering: shadow-billing job on (hourly)")
	}
	alrt := alerter.New(st, mail, 60*time.Second, env("NH_HEALTHCHECK_URL", ""))
	go alrt.Run(ctx)

	// Only trust X-Forwarded-For when a reverse proxy that rewrites it is
	// actually in front (ops/deploy/Caddyfile). Off by default: on a bare
	// :8080 the header is attacker-controlled and the auth rate limiter keys
	// on it.
	httpx.SetTrustProxy(env("NH_TRUST_PROXY", "false") == "true")

	// NH_COOKIE_SECURE defaults to false, so a missing or misspelled env var
	// would silently ship session cookies without Secure. Refuse to boot in
	// that state rather than serve it: if the base URL is not local, TLS is
	// expected and the cookie must be marked Secure.
	baseURL := env("NH_BASE_URL", "http://localhost:8080")
	cookieSecure := env("NH_COOKIE_SECURE", "false") == "true"
	if !cookieSecure && !isLocalBaseURL(baseURL) {
		log.Fatalf("refusing to start: NH_COOKIE_SECURE is not true but NH_BASE_URL is %q — "+
			"session cookies would be sent without the Secure flag over a public origin", baseURL)
	}

	// Inbound payments (PAY-1). Absent credentials = not configured, which is
	// the expected state until the India entity is registered: /v1/billing/topup
	// answers 503 and the webhook rejects every signature (an empty secret
	// verifies nothing). Nothing here is ever logged.
	pay := payments.Client{
		KeyID:         env("NH_RAZORPAY_KEY_ID", ""),
		KeySecret:     env("NH_RAZORPAY_KEY_SECRET", ""),
		WebhookSecret: env("NH_RAZORPAY_WEBHOOK_SECRET", ""),
		Currency:      env("NH_RAZORPAY_CURRENCY", "USD"),
	}
	if pay.Configured() {
		log.Printf("payments: razorpay enabled (currency %s)", pay.Currency)
		if pay.WebhookSecret == "" {
			// Orders could be created but no payment could ever be confirmed —
			// customers would be charged and never credited.
			log.Fatal("refusing to start: NH_RAZORPAY_KEY_ID is set but NH_RAZORPAY_WEBHOOK_SECRET is empty — " +
				"payments could be taken but never credited")
		}
	} else {
		log.Printf("payments: disabled (no NH_RAZORPAY_KEY_ID); top-up returns 503")
	}

	authRate, _ := strconv.Atoi(env("NH_AUTH_RATE_PER_MIN", "0"))
	h := server.New(server.Config{
		GatewayHost:    env("NH_GATEWAY_HOST", "gw.nodehive.io"),
		BaseURL:        baseURL,
		CookieSecure:   cookieSecure,
		AuthRatePerMin: authRate,
		Payments:       pay,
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

// isLocalBaseURL reports whether the configured origin is a local dev one, for
// which serving cookies without the Secure flag is legitimate (Secure cookies
// are not sent over plain http, so local http would break).
func isLocalBaseURL(u string) bool {
	h := strings.TrimPrefix(strings.TrimPrefix(u, "http://"), "https://")
	if i := strings.IndexAny(h, ":/"); i >= 0 {
		h = h[:i]
	}
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == ""
}
