// Package executor is the strictly serial command loop (§2.3): long-poll ->
// journal dedupe gate -> pipeline -> journal terminal -> resultq (retry until
// 2xx). Steady-state 401 anywhere -> AUTH REVOKED halt + 5-min retry.
package executor

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"nodehive/agent/internal/journal"
	"nodehive/agent/internal/pipeline"
	"nodehive/agent/internal/wire"
)

type Executor struct {
	Client *wire.Client
	J      *journal.Journal
	Deps   pipeline.Deps
	// VMIPFor resolves the reserved IP for REBOOT re-probes.
	VMIPFor func(instanceID string) string
	// OnAuthRevoked pauses the loop (heartbeater shares the signal).
	AuthRevoked func() bool
	PollWaitS   int
}

func (e *Executor) pollWait() int {
	if e.PollWaitS > 0 {
		return e.PollWaitS
	}
	return 30
}

// Run is the serial loop. It never executes two commands concurrently.
func (e *Executor) Run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if e.AuthRevoked != nil && e.AuthRevoked() {
			// AUTH REVOKED: stop executing, retry every 5 min (§2.3).
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Minute):
			}
			continue
		}
		cmds, err := e.Client.Poll(ctx, e.pollWait())
		if err != nil {
			if errors.Is(err, wire.ErrUnauthorized) {
				log.Printf("executor: AUTH REVOKED — halting execution; retrying auth every 5 min")
				select {
				case <-ctx.Done():
					return
				case <-time.After(5 * time.Minute):
				}
				continue
			}
			if ctx.Err() != nil {
				return
			}
			log.Printf("executor: poll: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		for _, cmd := range cmds {
			e.Handle(ctx, cmd)
		}
	}
}

// Handle executes one command with the journal dedupe gate, then posts the
// result until the control plane records it (first-result-wins server-side).
func (e *Executor) Handle(ctx context.Context, cmd wire.Command) {
	// Dedupe: a journaled terminal result is re-reported verbatim, never
	// re-executed (redelivery covers lost results).
	if term, ok, err := e.J.Terminal(cmd.ID); err == nil && ok {
		e.post(ctx, cmd.ID, resultFromEntry(term))
		return
	}

	// `received` with the FULL payload, fsync'd BEFORE any side effect (R-35).
	if entries, ok, _ := e.J.Lookup(cmd.ID); !ok || len(entries) == 0 {
		if err := e.J.Received(cmd.ID, cmd.Type, cmd.InstanceID, cmd.Payload); err != nil {
			// Never act un-journaled: report error without side effects.
			log.Printf("executor: journal received %s: %v", cmd.ID, err)
			e.post(ctx, cmd.ID, wire.Result{Status: "error", ErrorMessage: "journal write failed: " + err.Error()})
			return
		}
	}
	if err := e.J.Record(journal.Entry{CommandID: cmd.ID, Phase: journal.PhaseStarted}); err != nil {
		e.post(ctx, cmd.ID, wire.Result{Status: "error", ErrorMessage: "journal write failed: " + err.Error()})
		return
	}

	var res wire.Result
	switch cmd.Type {
	case "CREATE_VM":
		var p wire.CreatePayload
		if err := json.Unmarshal(cmd.Payload, &p); err != nil {
			res = wire.Result{Status: "error", ErrorMessage: "bad CREATE_VM payload: " + err.Error()}
			break
		}
		detail, err := pipeline.Create(ctx, e.Deps, cmd.ID, p)
		if err != nil {
			res = wire.Result{Status: "error", ErrorMessage: err.Error()}
		} else {
			res = wire.Result{Status: "ok", Detail: detail}
		}
	case "DELETE_VM":
		var p wire.DeletePayload
		if err := json.Unmarshal(cmd.Payload, &p); err != nil {
			res = wire.Result{Status: "error", ErrorMessage: "bad DELETE_VM payload: " + err.Error()}
			break
		}
		if err := pipeline.Delete(ctx, e.Deps, cmd.ID, p); err != nil {
			res = wire.Result{Status: "error", ErrorMessage: err.Error()}
		} else {
			res = wire.Result{Status: "ok"}
		}
	case "REBOOT_VM":
		var p wire.RebootPayload
		if err := json.Unmarshal(cmd.Payload, &p); err != nil {
			res = wire.Result{Status: "error", ErrorMessage: "bad REBOOT_VM payload: " + err.Error()}
			break
		}
		ip := ""
		if e.VMIPFor != nil {
			ip = e.VMIPFor(p.VMName)
		}
		if err := pipeline.Reboot(ctx, e.Deps, cmd.ID, p, ip); err != nil {
			res = wire.Result{Status: "error", ErrorMessage: err.Error()}
		} else {
			res = wire.Result{Status: "ok"}
		}
	default:
		res = wire.Result{Status: "error", ErrorMessage: "unknown command type " + cmd.Type}
	}

	// Journal the terminal phase BEFORE posting (restart re-reports it).
	if res.Status == "ok" {
		if err := e.J.OK(cmd.ID, res.Detail); err != nil {
			log.Printf("executor: journal ok %s: %v", cmd.ID, err)
		}
	} else {
		if err := e.J.Errorf(cmd.ID, "%s", res.ErrorMessage); err != nil {
			log.Printf("executor: journal error %s: %v", cmd.ID, err)
		}
	}
	e.post(ctx, cmd.ID, res)
}

// post retries until 2xx (resultq contract). 401 aborts — the auth-revoked
// loop owns retries from there; redelivery re-reports the journaled result.
func (e *Executor) post(ctx context.Context, commandID string, r wire.Result) {
	backoff := time.Second
	for {
		err := e.Client.PostResult(ctx, commandID, r)
		if err == nil {
			return
		}
		if errors.Is(err, wire.ErrUnauthorized) || ctx.Err() != nil {
			return
		}
		log.Printf("resultq: %s: %v (retrying in %s)", commandID, err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func resultFromEntry(e journal.Entry) wire.Result {
	if e.Phase == journal.PhaseOK {
		r := wire.Result{Status: "ok"}
		if len(e.Detail) > 0 {
			var d any
			if json.Unmarshal(e.Detail, &d) == nil {
				r.Detail = d
			}
		}
		return r
	}
	return wire.Result{Status: "error", ErrorMessage: e.Error}
}
