// Package wgwatch reads `wg show <iface> latest-handshakes` every 60 s; a
// handshake age > 180 s triggers exactly ONE `wg-quick down/up` bounce per
// stall (debounced). Exports wg_handshake_age_s for the heartbeat (R-17).
package wgwatch

import (
	"context"
	"log"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"nodehive/agent/internal/run"
)

type Watcher struct {
	Run       run.Runner
	Interface string
	Now       func() time.Time

	age          atomic.Int64 // seconds; -1 = unknown
	bouncedStall atomic.Bool  // true once we bounced for the current stall
}

func New(r run.Runner, iface string) *Watcher {
	w := &Watcher{Run: r, Interface: iface, Now: time.Now}
	w.age.Store(-1)
	return w
}

// AgeSeconds feeds the heartbeat. -1 means "no handshake observed yet"; the
// heartbeat reports a large age, which is the honest signal.
func (w *Watcher) AgeSeconds() int {
	a := w.age.Load()
	if a < 0 {
		return 1 << 20 // never-handshaked: effectively infinite age
	}
	return int(a)
}

func (w *Watcher) Tick(ctx context.Context) {
	out, _, err := w.Run(ctx, "wg", "show", w.Interface, "latest-handshakes")
	if err != nil {
		log.Printf("wgwatch: %v", err)
		return
	}
	// Output: "<pubkey>\t<unix-seconds>" (0 = never).
	var newest int64
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		ts, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		if ts > newest {
			newest = ts
		}
	}
	if newest == 0 {
		w.age.Store(-1)
	} else {
		w.age.Store(w.Now().Unix() - newest)
	}

	ageS := w.AgeSeconds()
	if ageS > 180 {
		if w.bouncedStall.CompareAndSwap(false, true) {
			log.Printf("wgwatch: handshake age %ds > 180s — bouncing %s (once per stall)", ageS, w.Interface)
			if _, _, err := w.Run(ctx, "wg-quick", "down", w.Interface); err != nil {
				log.Printf("wgwatch: down: %v", err)
			}
			if _, _, err := w.Run(ctx, "wg-quick", "up", w.Interface); err != nil {
				log.Printf("wgwatch: up: %v", err)
			}
		}
	} else {
		w.bouncedStall.Store(false) // healthy again: re-arm
	}
}

func (w *Watcher) Run60s(ctx context.Context) {
	t := time.NewTicker(60 * time.Second)
	defer t.Stop()
	w.Tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Tick(ctx)
		}
	}
}
