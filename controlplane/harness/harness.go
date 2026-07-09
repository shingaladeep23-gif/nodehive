// Package harness is the sanctioned boot seam for the TE-0 test estate
// (qa-lead harness/env.go): it assembles the monolith — store, scheduler,
// sweeper, HTTP surface, capture mailer — for in-process tests, without
// exposing internal packages to /qa.
package harness

import (
	"context"
	"net/http"
	"time"

	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/scheduler"
	"nodehive/controlplane/internal/server"
	"nodehive/controlplane/internal/store"
	"nodehive/controlplane/internal/sweeper"
)

type (
	Store     = store.Store
	Capture   = mailer.Capture
	Scheduler = scheduler.Scheduler
)

type Env struct {
	St      *Store
	Mail    *Capture
	Handler http.Handler
	cancel  context.CancelFunc
}

// BootOpt tweaks the assembled monolith; no options = production defaults
// (resume off), so existing tests are byte-identical.
type BootOpt func(*scheduler.Scheduler, *sweeper.Sweeper)

// WithResume enables the Track S #4 resume step (the NH_RESUME_AFTER_S seam);
// renter notices land in the Capture mailer.
func WithResume(after time.Duration) BootOpt {
	return func(_ *scheduler.Scheduler, swp *sweeper.Sweeper) { swp.ResumeAfter = after }
}

// Boot opens the DB, applies migrations, and starts scheduler + sweeper at the
// given tick. GatewayHost matches the §2.1 ssh_command contract.
func Boot(ctx context.Context, dsn, migrationsDir, gatewayHost string, tick time.Duration, opts ...BootOpt) (*Env, error) {
	st, err := store.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(ctx, migrationsDir); err != nil {
		return nil, err
	}
	mail := &mailer.Capture{}
	sched := scheduler.New(st, tick)
	swp := sweeper.New(st, tick)
	swp.Mail = mail
	for _, o := range opts {
		o(sched, swp)
	}
	runCtx, cancel := context.WithCancel(ctx)
	go sched.Run(runCtx)
	go swp.Run(runCtx)
	h := server.New(server.Config{GatewayHost: gatewayHost, CookieSecure: false}, st, mail, sched)
	return &Env{St: st, Mail: mail, Handler: h, cancel: cancel}, nil
}

// ResetSchema drops and recreates the public schema (scratch databases only).
func ResetSchema(ctx context.Context, dsn string) error {
	st, err := store.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer st.Pool.Close()
	_, err = st.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`)
	return err
}

func (e *Env) Close() { e.cancel(); e.St.Pool.Close() }
