package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nodehive/controlplane/harness"
	"nodehive/mockhived"
)

// Track S #4 e2e (design/execution/track-s-checkpoint-resume.md §4): an
// instance RUNNING on host-1 survives host loss by re-placement — host-1 goes
// silent, the flagged sweeper re-REQUESTs the instance under the origin-image
// constraint, the scheduler lands it on host-2, and the CREATE payload carries
// the checkpoint prefix. The renter is notified and new fingerprints stored.
//
// This test boots its own env (resume enabled via harness.WithResume); the
// shared rig keeps production defaults so every other test proves the flag-off
// path unchanged.
func TestResumeHostLossEndToEnd(t *testing.T) {
	e := startEnvWith(t, harness.WithResume(5*time.Minute))
	ctx := context.Background()

	// Account + key + admin, as in bringUp.
	var acc struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "resume@e2e.test", "password": "a-very-long-password"}, &acc, ""); s != 201 {
		t.Fatalf("signup: %d", s)
	}
	e.verifyLastEmail()
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "main", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatal("add key")
	}
	var keys []struct {
		ID string `json:"id"`
	}
	e.do("GET", "/v1/ssh-keys", nil, &keys, "")
	e.sql(`UPDATE accounts SET is_admin=true, instance_quota=5 WHERE id=$1`, acc.ID)
	e.sql(`INSERT INTO images (filename, sha256, status) VALUES ('nodehive-ubuntu2404-nv550-v1.qcow2','deadbeef','CURRENT')`)

	// Two hosts, each with its own mockhived (same instance type; mockhived
	// reports the CURRENT image in images_ok, so both are resume-compatible).
	type hostInfo struct{ id, cancelKey string }
	var hosts []hostInfo
	cancels := map[string]context.CancelFunc{}
	for _, name := range []string{"host-1", "host-2"} {
		var hr struct {
			HostID          string `json:"host_id"`
			EnrollmentToken string `json:"enrollment_token"`
		}
		if s := e.do("POST", "/v1/admin/hosts", map[string]any{
			"name": name, "instance_type": "rtx4090.1x",
			"port_block_start": 20000 + 1000*len(hosts), "disk_budget_gb": 2000,
		}, &hr, ""); s != 201 {
			t.Fatalf("create %s: %d", name, s)
		}
		stateDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(stateDir, "control.ctl"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		actx, acancel := context.WithCancel(ctx)
		t.Cleanup(acancel)
		cancels[name] = acancel
		a := mockhived.New(mockhived.Config{
			APIURL: e.ts.URL, EnrollToken: hr.EnrollmentToken,
			ControlFile: filepath.Join(stateDir, "control.ctl"), StateDir: stateDir,
			HeartbeatInterval: 250 * time.Millisecond, ExitFn: func(int) {},
		})
		go func() { _ = a.Run(actx) }()
		hosts = append(hosts, hostInfo{id: hr.HostID, cancelKey: name})
	}
	for _, h := range hosts {
		waitHostHeartbeat(t, e, h.id, 10*time.Second)
		if s := e.do("PATCH", "/v1/admin/hosts/"+h.id, map[string]string{"status": "ONLINE"}, nil, ""); s != 200 {
			t.Fatalf("PATCH ONLINE %s: %d", h.id, s)
		}
	}

	// Launch pinned to host-1 so the starting placement is deterministic.
	var inst struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/instances", map[string]any{
		"ssh_key_id": keys[0].ID, "instance_type": "rtx4090.1x", "name": "resume-vm", "host_id": hosts[0].id,
	}, &inst, ""); s != 201 {
		t.Fatalf("create instance: %d", s)
	}
	e.waitInstanceState(inst.ID, "RUNNING", 25*time.Second)
	var fp1 string
	_ = e.st.Pool.QueryRow(ctx, `SELECT host_key_fingerprints->>0 FROM instances WHERE id=$1`, inst.ID).Scan(&fp1)

	// Host loss: kill agent-1, then compress the ResumeAfter threshold with SQL
	// skew (qa-lead sanctioned) so the sweeper sees a long-dead host.
	cancels["host-1"]()
	time.Sleep(400 * time.Millisecond) // let the last in-flight heartbeat land
	e.sql(`UPDATE hosts SET last_heartbeat_at = now() - interval '10 minutes' WHERE id=$1`, hosts[0].id)

	// Resume: RUNNING again on host-2 (one poll for both, so the stale
	// RUNNING-on-host-1 row before the sweeper fires can't satisfy the wait).
	// The R-13 pin to host-1 must not survive the resume (pin-clearing rule).
	deadline := time.Now().Add(25 * time.Second)
	for {
		var state, hostID string
		_ = e.st.Pool.QueryRow(ctx, `SELECT state, COALESCE(host_id::text,'') FROM instances WHERE id=$1`, inst.ID).Scan(&state, &hostID)
		if state == "RUNNING" && hostID == hosts[1].id {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("instance never resumed RUNNING on host-2: state=%s host=%s", state, hostID)
		}
		time.Sleep(200 * time.Millisecond)
	}

	// The resume placement pinned the origin image and shipped the checkpoint ref.
	if got := countEvents(e, inst.ID, "instance.resuming"); got != 1 {
		t.Fatalf("expected 1 instance.resuming event, got %d", got)
	}
	var ckpt, img string
	_ = e.st.Pool.QueryRow(ctx, `SELECT payload->>'restore_checkpoint', payload->>'image_version'
		FROM commands WHERE instance_id=$1 AND host_id=$2 AND type='CREATE_VM'`, inst.ID, hosts[1].id).Scan(&ckpt, &img)
	if ckpt == "" || img != "nodehive-ubuntu2404-nv550-v1.qcow2" {
		t.Fatalf("resume CREATE payload: restore_checkpoint=%q image_version=%q", ckpt, img)
	}
	if e.mail.ResumeNoticeCount() != 1 {
		t.Fatalf("expected 1 renter resume notice, got %d", e.mail.ResumeNoticeCount())
	}
	// Fingerprints re-stored from the resume CREATE result (R-28 stays honest
	// after a resume). mockhived's fingerprints are stable per vm_name by fixture
	// contract, so presence — not difference — is the observable here.
	var fp2 string
	_ = e.st.Pool.QueryRow(ctx, `SELECT host_key_fingerprints->>0 FROM instances WHERE id=$1`, inst.ID).Scan(&fp2)
	if fp2 == "" || fp1 == "" {
		t.Fatalf("fingerprints must be stored before and after resume: old=%q new=%q", fp1, fp2)
	}
}

// waitHostHeartbeat waits for a specific host (by id) to have a heartbeat.
func waitHostHeartbeat(t *testing.T, e *env, hostID string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var hb *time.Time
		_ = e.st.Pool.QueryRow(context.Background(), `SELECT last_heartbeat_at FROM hosts WHERE id=$1`, hostID).Scan(&hb)
		if hb != nil {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("host %s never heartbeated", hostID)
}
