// mockhived CLI — the ONE protocol fixture (R-31), runnable standalone against
// a local or staging monolith.
package main

import (
	"context"
	"flag"
	"log"
	"os/signal"
	"syscall"
	"time"

	"nodehive/mockhived"
)

func main() {
	apiURL := flag.String("api-url", "http://localhost:8080", "control-plane base URL")
	enroll := flag.String("enroll-token", "", "nh_enroll_ token (first run)")
	control := flag.String("control-file", "", "failure-vocabulary control file")
	stateDir := flag.String("state-dir", "mockhived-state", "identity + dedupe persistence")
	hb := flag.Duration("hb-interval", 15*time.Second, "heartbeat interval")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	a := mockhived.New(mockhived.Config{
		APIURL: *apiURL, EnrollToken: *enroll, ControlFile: *control,
		StateDir: *stateDir, HeartbeatInterval: *hb,
	})
	if err := a.Run(ctx); err != nil {
		log.Fatal(err)
	}
}
