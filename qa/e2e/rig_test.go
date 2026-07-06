package e2e

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nodehive/mockhived"
)

// rig is the shared bring-up used by the Go-Live Gate (WS-6) and the chaos rows
// (WS-8): one verified+admin account, one host registered to DRAINING with a
// mockhived agent heartbeating, one CURRENT image, one ssh key.
type rig struct {
	e           *env
	ctx         context.Context
	accountID   string
	hostID      string
	keyID       string
	controlFile string
	mkAgent     func(ctx context.Context)
	cancelAgent context.CancelFunc
}

func bringUp(t *testing.T) *rig {
	t.Helper()
	e := startEnv(t)
	ctx := context.Background()
	r := &rig{e: e, ctx: ctx}

	var acc struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "gate@e2e.test", "password": "a-very-long-password"}, &acc, ""); s != 201 {
		t.Fatalf("signup: %d", s)
	}
	r.accountID = acc.ID
	link := e.mail.LastLink()
	if link == "" {
		t.Fatal("no verification mail captured")
	}
	e.do("GET", link[strings.Index(link, "/v1/"):], nil, nil, "")
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "main", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatalf("add key: %d", s)
	}
	var keys []struct {
		ID string `json:"id"`
	}
	e.do("GET", "/v1/ssh-keys", nil, &keys, "")
	if len(keys) == 0 {
		t.Fatal("no ssh key")
	}
	r.keyID = keys[0].ID

	e.sql(`UPDATE accounts SET is_admin=true, instance_quota=5 WHERE id=$1`, acc.ID)
	var hr struct {
		HostID          string `json:"host_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/admin/hosts", map[string]any{
		"name": "host-1", "instance_type": "rtx4090.1x", "port_block_start": 20000, "disk_budget_gb": 2000,
	}, &hr, ""); s != 201 {
		t.Fatalf("create host: %d", s)
	}
	r.hostID = hr.HostID
	e.sql(`INSERT INTO images (filename, sha256, status) VALUES ('nodehive-ubuntu2404-nv550-v1.qcow2','deadbeef','CURRENT')`)

	stateDir := t.TempDir()
	r.controlFile = filepath.Join(stateDir, "control.ctl")
	if err := os.WriteFile(r.controlFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.mkAgent = func(c context.Context) {
		a := mockhived.New(mockhived.Config{
			APIURL: e.ts.URL, EnrollToken: hr.EnrollmentToken, ControlFile: r.controlFile,
			StateDir: stateDir, HeartbeatInterval: 250 * time.Millisecond, ExitFn: func(int) {},
		})
		go func() { _ = a.Run(c) }()
	}
	actx, acancel := context.WithCancel(ctx)
	r.cancelAgent = acancel
	t.Cleanup(acancel)
	r.mkAgent(actx)
	r.waitHostReady(10 * time.Second)
	return r
}

// waitHostReady blocks until the host is DRAINING with a fresh, reachable
// heartbeat — register flips DRAINING synchronously, but the first heartbeat
// lands one interval later, so callers must wait for both (avoids a race).
func (r *rig) waitHostReady(timeout time.Duration) {
	r.e.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		h := r.host()
		if h.Status == "DRAINING" && h.LastHeartbeat != nil && h.Reachable {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	r.e.t.Fatal("host never reached DRAINING with a fresh, reachable heartbeat")
}

// restartAgent starts a fresh mockhived (resumes from the state dir).
func (r *rig) restartAgent() {
	actx, acancel := context.WithCancel(r.ctx)
	r.cancelAgent = acancel
	r.e.t.Cleanup(acancel)
	r.mkAgent(actx)
}

type hostView struct {
	ID            string  `json:"id"`
	Status        string  `json:"status"`
	LastHeartbeat *string `json:"last_heartbeat_at"`
	Reachable     bool    `json:"host_reachable"`
}

func (r *rig) host() hostView {
	var hosts []hostView
	r.e.do("GET", "/v1/admin/hosts", nil, &hosts, "")
	if len(hosts) == 0 {
		return hostView{}
	}
	return hosts[0]
}

func (r *rig) waitHostStatus(status string, timeout time.Duration) {
	r.e.t.Helper()
	deadline := time.Now().Add(timeout)
	last := ""
	for time.Now().Before(deadline) {
		h := r.host()
		last = h.Status
		if h.Status == status {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	r.e.t.Fatalf("host never reached %s (last: %s)", status, last)
}

func (r *rig) setOnline() {
	r.e.t.Helper()
	if s := r.e.do("PATCH", "/v1/admin/hosts/"+r.hostID, map[string]string{"status": "ONLINE"}, nil, ""); s != 200 {
		r.e.t.Fatalf("PATCH ONLINE: %d", s)
	}
	r.waitHostStatus("ONLINE", 5*time.Second)
}

// launch creates an instance and waits for RUNNING. When pin is true the instance
// is admin-pinned to the host (R-13) and lands even though the host is DRAINING.
func (r *rig) launch(name string, pin bool) string {
	r.e.t.Helper()
	body := map[string]any{"ssh_key_id": r.keyID, "instance_type": "rtx4090.1x", "name": name}
	if pin {
		body["host_id"] = r.hostID
	}
	var inst struct {
		ID string `json:"id"`
	}
	if s := r.e.do("POST", "/v1/instances", body, &inst, ""); s != 201 {
		r.e.t.Fatalf("create %s: %d", name, s)
	}
	r.e.waitInstanceState(inst.ID, "RUNNING", 25*time.Second)
	return inst.ID
}

func countEvents(e *env, entityID, eventType string) int {
	var n int
	_ = e.st.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM events WHERE entity_id=$1 AND event_type=$2`, entityID, eventType).Scan(&n)
	return n
}
