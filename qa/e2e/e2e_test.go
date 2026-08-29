// Package e2e is the TE-0 suite core (T15/S1.8): the merge-blocking
// mockhived-to-RUNNING proof (R-36 compensating control) plus Tier-A journey
// rows (J03/J04 partial/J06-adjacent/J07/J12) and the three partial-unique
// constraint proofs — all zero-hardware, against a real Postgres.
//
// Requires DATABASE_URL (a scratch database; the suite DROPS and recreates the
// public schema). Skipped otherwise.
package e2e

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nodehive/controlplane/harness"
	"nodehive/mockhived"
)

// outageGate wraps the handler so a test can simulate a control-plane outage by
// returning 503 on every request (the httptest port stays stable so the agent's
// captured APIURL keeps working). Default (down=false) is a pass-through, so
// existing tests are unaffected.
type outageGate struct {
	h    http.Handler
	down atomic.Bool
}

func (g *outageGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if g.down.Load() {
		http.Error(w, "control plane unavailable", http.StatusServiceUnavailable)
		return
	}
	g.h.ServeHTTP(w, r)
}

// fakeSSHKey builds an H8-shaped key with a decodable base64 blob.
func fakeSSHKey(seed string) string {
	blob := base64.StdEncoding.EncodeToString([]byte("e2e-fake-ed25519-key-material-" + seed))
	return "ssh-ed25519 " + blob + " " + seed + "@e2e"
}

var validKey = fakeSSHKey("main")

type env struct {
	t    *testing.T
	st   *harness.Store
	ts   *httptest.Server
	mail *harness.Capture
	cli  *http.Client
	gate *outageGate
}

func startEnv(t *testing.T) *env { return startEnvWith(t) }

// startEnvWith boots the monolith with harness options (no options = production
// defaults, so the shared-path tests stay byte-identical).
func startEnvWith(t *testing.T, opts ...harness.BootOpt) *env {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping e2e (CI provides postgres:16)")
	}
	ctx := context.Background()
	if err := harness.ResetSchema(ctx, dsn); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	he, err := harness.Boot(ctx, dsn, migrationsDir(t), "gw.nodehive.io", 250*time.Millisecond, opts...)
	if err != nil {
		t.Fatalf("boot: %v", err)
	}
	t.Cleanup(he.Close)

	gate := &outageGate{h: he.Handler}
	ts := httptest.NewServer(gate)
	t.Cleanup(ts.Close)

	jar, _ := cookiejar.New(nil)
	return &env{t: t, st: he.St, ts: ts, mail: he.Mail, cli: &http.Client{Jar: jar, Timeout: 40 * time.Second}, gate: gate}
}

func migrationsDir(t *testing.T) string {
	t.Helper()
	for _, d := range []string{"../../migrations", "migrations"} {
		if _, err := os.Stat(d); err == nil {
			return d
		}
	}
	t.Fatal("migrations dir not found")
	return ""
}

// verifyLastEmail consumes the captured verification link. The emailed link
// targets the dashboard page (/verify-email); the token is extracted and
// presented to the strict /v1 endpoint so a bad token still fails the test.
func (e *env) verifyLastEmail() {
	e.t.Helper()
	link := e.mail.LastLink()
	if link == "" {
		e.t.Fatal("no verification mail captured")
	}
	i := strings.Index(link, "token=")
	if i < 0 {
		e.t.Fatalf("verification link has no token: %q", link)
	}
	if s := e.do("GET", "/v1/auth/verify-email?"+link[i:], nil, nil, ""); s != 200 {
		e.t.Fatalf("verify-email: %d", s)
	}
}

// do issues a JSON request with the session jar; bearer overrides cookie auth.
//
// NOTE: e.cli's jar accumulates every cookie this env has ever received, so a
// call here that passes a bearer token STILL carries any session cookie
// already in the jar (resolvePrincipal checks the cookie first and returns
// before ever looking at the header — server.go:233). That makes `do` unsafe
// for asserting API-key-only behavior once the env has an admin/user session
// logged in; use doBearerOnly for that (FIX-6).
func (e *env) do(method, path string, body any, out any, bearer string) int {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, rd)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := e.cli.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

// doBearerOnly issues a request carrying ONLY the given bearer token — a
// fresh http.Client with no cookie jar, so no session cookie the env's shared
// client happens to hold can ride along. Use this whenever a test's claim is
// specifically about API-key authentication; `do` cannot make that claim once
// any login has happened on the same env; see the note on `do`.
func (e *env) doBearerOnly(method, path string, body any, out any, bearer string) int {
	e.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, rd)
	if err != nil {
		e.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+bearer)
	cli := &http.Client{Timeout: 40 * time.Second} // deliberately no Jar
	resp, err := cli.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func (e *env) waitInstanceState(id, want string, timeout time.Duration) {
	e.t.Helper()
	deadline := time.Now().Add(timeout)
	last := ""
	for time.Now().Before(deadline) {
		var d struct {
			State string `json:"state"`
		}
		e.do("GET", "/v1/instances/"+id, nil, &d, "")
		last = d.State
		if d.State == want {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	e.t.Fatalf("instance %s never reached %s (last: %s)", id, want, last)
}

func (e *env) sql(q string, args ...any) {
	e.t.Helper()
	if _, err := e.st.Pool.Exec(context.Background(), q, args...); err != nil {
		e.t.Fatalf("sql %q: %v", q, err)
	}
}

func TestSprint1EndToEnd(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	var accountID, hostID, enrollToken, apiToken string
	var instance1, instance2, instance3 string

	t.Run("signup_verify_keys", func(t *testing.T) {
		// 422 weak_password (AC-1 floor).
		if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "founder@e2e.test", "password": "short"}, nil, ""); s != 422 {
			t.Fatalf("weak password: %d", s)
		}
		var acc struct {
			ID string `json:"id"`
		}
		if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "founder@e2e.test", "password": "a-very-long-password"}, &acc, ""); s != 201 {
			t.Fatalf("signup: %d", s)
		}
		accountID = acc.ID
		// 409 email_taken.
		if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "founder@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 409 {
			t.Fatalf("dup signup: %d", s)
		}
		// Email verification gates the first SSH key (R-01).
		if s := e.do("POST", "/v1/ssh-keys", map[string]string{"public_key": validKey}, nil, ""); s != 403 {
			t.Fatalf("pre-verify key add must be 403 email_unverified: %d", s)
		}
		e.verifyLastEmail()
		// H8: invalid key corpus (single representative; full corpus is unit-tested).
		if s := e.do("POST", "/v1/ssh-keys", map[string]string{"public_key": "-----BEGIN OPENSSH PRIVATE KEY-----"}, nil, ""); s != 422 {
			t.Fatalf("private-key paste must be 422: %d", s)
		}
		if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "main", "public_key": validKey}, nil, ""); s != 201 {
			t.Fatalf("valid key: %d", s)
		}
		// 409 duplicate_key.
		if s := e.do("POST", "/v1/ssh-keys", map[string]string{"public_key": validKey}, nil, ""); s != 409 {
			t.Fatalf("dup key: %d", s)
		}
		// Cap: 5/account -> 422 on the 6th (R-19).
		for i := 0; i < 4; i++ {
			k := fakeSSHKey(fmt.Sprintf("extra%d", i))
			if s := e.do("POST", "/v1/ssh-keys", map[string]string{"public_key": k}, nil, ""); s != 201 {
				t.Fatalf("key %d: %d", i, s)
			}
		}
		if s := e.do("POST", "/v1/ssh-keys", map[string]string{"public_key": fakeSSHKey("sixth")}, nil, ""); s != 422 {
			t.Fatal("6th key must be 422")
		}
	})

	t.Run("api_key_no_escalation", func(t *testing.T) {
		var k struct {
			Token string `json:"token"`
		}
		if s := e.do("POST", "/v1/api-keys", map[string]string{"name": "ci"}, &k, ""); s != 201 {
			t.Fatalf("api key create: %d", s)
		}
		if !strings.HasPrefix(k.Token, "nh_live_") {
			t.Fatalf("token prefix: %s", k.Token)
		}
		apiToken = k.Token
		// key -> key escalation blocked (session-only create).
		cli2 := &http.Client{}
		req, _ := http.NewRequest("POST", e.ts.URL+"/v1/api-keys", bytes.NewReader([]byte(`{"name":"evil"}`)))
		req.Header.Set("Authorization", "Bearer "+apiToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := cli2.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 403 {
			t.Fatalf("key->key must be 403: %d", resp.StatusCode)
		}
	})

	t.Run("admin_host_and_image", func(t *testing.T) {
		// Exactly one admin at launch, flipped via SQL (§2.1 auth table).
		e.sql(`UPDATE accounts SET is_admin=true, instance_quota=5 WHERE id=$1`, accountID)
		var resp struct {
			HostID          string `json:"host_id"`
			EnrollmentToken string `json:"enrollment_token"`
		}
		if s := e.do("POST", "/v1/admin/hosts", map[string]any{
			"name": "host-1", "instance_type": "rtx4090.1x", "port_block_start": 20000, "disk_budget_gb": 2000,
		}, &resp, ""); s != 201 {
			t.Fatalf("admin create host: %d", s)
		}
		hostID, enrollToken = resp.HostID, resp.EnrollmentToken
		if !strings.HasPrefix(enrollToken, "nh_enroll_") {
			t.Fatalf("enroll prefix: %s", enrollToken)
		}
		// Bad block rejected.
		if s := e.do("POST", "/v1/admin/hosts", map[string]any{
			"name": "host-bad", "instance_type": "rtx4090.1x", "port_block_start": 60000, "disk_budget_gb": 100,
		}, nil, ""); s != 422 {
			t.Fatal("port_block_start > 59000 must be rejected (R-11)")
		}
		// Image registry: one CURRENT row (founder SQL per §2.7).
		e.sql(`INSERT INTO images (filename, sha256, status) VALUES ('nodehive-ubuntu2404-nv550-v1.qcow2','deadbeef','CURRENT')`)
	})

	// mockhived: register -> DRAINING (R-12), heartbeats begin.
	stateDir := t.TempDir()
	controlFile := filepath.Join(stateDir, "control.ctl")
	if err := os.WriteFile(controlFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	agentCtx, agentCancel := context.WithCancel(ctx)
	var agentCancels []context.CancelFunc // parent-scoped: agents outlive subtests
	t.Cleanup(func() {
		for _, c := range agentCancels {
			c()
		}
	})
	newAgent := func(c context.Context, exitFn func(int)) {
		a := mockhived.New(mockhived.Config{
			APIURL: e.ts.URL, EnrollToken: enrollToken, ControlFile: controlFile,
			StateDir: stateDir, HeartbeatInterval: 250 * time.Millisecond, ExitFn: exitFn,
		})
		go func() { _ = a.Run(c) }()
	}
	newAgent(agentCtx, func(int) { agentCancel() })
	t.Cleanup(agentCancel)

	t.Run("register_lands_draining", func(t *testing.T) {
		deadline := time.Now().Add(10 * time.Second)
		for {
			var hosts []struct {
				ID            string  `json:"id"`
				Status        string  `json:"status"`
				LastHeartbeat *string `json:"last_heartbeat_at"`
				Reachable     bool    `json:"host_reachable"`
			}
			e.do("GET", "/v1/admin/hosts", nil, &hosts, "")
			if len(hosts) > 0 && hosts[0].Status == "DRAINING" && hosts[0].LastHeartbeat != nil {
				if !hosts[0].Reachable {
					t.Fatal("host with fresh heartbeat + low handshake age must be reachable (R-17)")
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("host never reached DRAINING with a heartbeat")
			}
			time.Sleep(150 * time.Millisecond)
		}
		// Token burned: re-register must 401.
		st := e.do("POST", "/agent/register", map[string]any{"enrollment_token": enrollToken, "wg_pubkey": "x", "agent_version": "y"}, nil, "")
		if st != 401 {
			t.Fatalf("burned enrollment token must 401: %d", st)
		}
	})

	t.Run("draining_gets_no_placement_then_online", func(t *testing.T) {
		var keys []struct {
			ID string `json:"id"`
		}
		e.do("GET", "/v1/ssh-keys", nil, &keys, "")
		var inst struct {
			ID    string `json:"id"`
			State string `json:"state"`
		}
		if s := e.do("POST", "/v1/instances", map[string]string{"ssh_key_id": keys[0].ID, "instance_type": "rtx4090.1x", "name": "demo-1"}, &inst, ""); s != 201 {
			t.Fatalf("create: %d", s)
		}
		instance1 = inst.ID
		time.Sleep(1200 * time.Millisecond) // several scheduler passes
		var d struct {
			State string `json:"state"`
		}
		e.do("GET", "/v1/instances/"+instance1, nil, &d, "")
		if d.State != "REQUESTED" {
			t.Fatalf("DRAINING host must get no placement; state=%s (R-12)", d.State)
		}
		if s := e.do("PATCH", "/v1/admin/hosts/"+hostID, map[string]string{"status": "ONLINE"}, nil, ""); s != 200 {
			t.Fatalf("PATCH ONLINE: %d", s)
		}
		e.waitInstanceState(instance1, "RUNNING", 20*time.Second)
	})

	t.Run("running_detail_contract", func(t *testing.T) {
		var d struct {
			SSHCommand   *string  `json:"ssh_command"`
			Fingerprints []string `json:"host_key_fingerprints"`
			ImageVersion *string  `json:"image_version"`
			SSHPort      *int     `json:"ssh_port"`
			Reachable    bool     `json:"host_reachable"`
		}
		e.do("GET", "/v1/instances/"+instance1, nil, &d, "")
		if d.SSHCommand == nil || *d.SSHCommand != "ssh ubuntu@gw.nodehive.io -p 20000" {
			t.Fatalf("ssh_command: %v (cursor must start at block start)", d.SSHCommand)
		}
		if len(d.Fingerprints) == 0 || !strings.HasPrefix(d.Fingerprints[0], "SHA256:") {
			t.Fatalf("fingerprints missing (R-28 launch-blocking): %v", d.Fingerprints)
		}
		if d.ImageVersion == nil || *d.ImageVersion != "nodehive-ubuntu2404-nv550-v1.qcow2" {
			t.Fatalf("image_version not stamped from CURRENT (R-10): %v", d.ImageVersion)
		}
		if !d.Reachable {
			t.Fatal("host_reachable must be true")
		}
		// instance-types availability (multi-class catalog): the rtx4090.1x host's
		// only GPU is ALLOCATED -> 0 available in that class; other classes have
		// no hosts so also 0.
		var types []struct {
			ID             string `json:"id"`
			AvailableCount int    `json:"available_count"`
		}
		e.do("GET", "/v1/instance-types", nil, &types, "")
		var launch *int
		for i := range types {
			if types[i].ID == "rtx4090.1x" {
				launch = &types[i].AvailableCount
			}
		}
		if launch == nil || *launch != 0 {
			t.Fatalf("rtx4090.1x must be present with 0 available: %+v", types)
		}
	})

	t.Run("reboot_409_delete_waits", func(t *testing.T) {
		// ack-then-die: the reboot is ACKED, then the agent vanishes (J12 family).
		if err := os.WriteFile(controlFile, []byte("ack-then-die\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if s := e.do("POST", "/v1/instances/"+instance1+"/reboot", nil, nil, ""); s != 202 {
			t.Fatalf("reboot: %d", s)
		}
		// Wait until the command is ACKED (agent died holding it).
		deadline := time.Now().Add(10 * time.Second)
		for {
			var status string
			_ = e.st.Pool.QueryRow(ctx, `SELECT status FROM commands WHERE instance_id=$1 AND type='REBOOT_VM'`, instance1).Scan(&status)
			if status == "ACKED" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("reboot never ACKED (status=%s)", status)
			}
			time.Sleep(100 * time.Millisecond)
		}
		// Second reboot while in flight -> 409 command_in_flight (R-02).
		if s := e.do("POST", "/v1/instances/"+instance1+"/reboot", nil, nil, ""); s != 409 {
			t.Fatal("second reboot must be 409 command_in_flight")
		}
		// DELETE during in-flight reboot -> accepted, waits for reboot terminal (R-02).
		if s := e.do("DELETE", "/v1/instances/"+instance1, nil, nil, ""); s != 202 {
			t.Fatal("delete during reboot must be 202")
		}
		var d struct {
			State string `json:"state"`
		}
		e.do("GET", "/v1/instances/"+instance1, nil, &d, "")
		if d.State != "RUNNING" {
			t.Fatalf("instance must stay RUNNING until reboot terminal: %s", d.State)
		}

		// Agent restart resumes via state-dir; clear the verb first.
		if err := os.WriteFile(controlFile, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		agent2Ctx, agent2Cancel := context.WithCancel(ctx)
		agentCancels = append(agentCancels, agent2Cancel)
		newAgent(agent2Ctx, func(int) { agent2Cancel() })

		// Compress the 10-min ACKED sweep with SQL skew (qa-lead sanctioned).
		e.sql(`UPDATE commands SET acked_at = acked_at - interval '11 minutes' WHERE instance_id=$1 AND status='ACKED'`, instance1)

		// Reboot redelivers -> ok -> delete_requested kicks in -> DELETING -> DESTROYED.
		e.waitInstanceState(instance1, "DESTROYED", 25*time.Second)
		var gpuStatus string
		_ = e.st.Pool.QueryRow(ctx, `SELECT status FROM gpus WHERE host_id=$1`, hostID).Scan(&gpuStatus)
		if gpuStatus != "AVAILABLE" {
			t.Fatalf("GPU must be AVAILABLE after destroy: %s", gpuStatus)
		}
		if s := e.do("DELETE", "/v1/instances/"+instance1, nil, nil, ""); s != 409 {
			t.Fatal("second delete must be 409 already_destroyed")
		}
		if s := e.do("POST", "/v1/instances/"+instance1+"/reboot", nil, nil, ""); s != 409 {
			t.Fatal("reboot on DESTROYED must be 409 not_running")
		}
	})

	t.Run("fail_create_once_retry", func(t *testing.T) {
		// J03: injected CREATE failure, command retries, instance recovers.
		if err := os.WriteFile(controlFile, []byte("fail-create-once\nduplicate-result\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var keys []struct {
			ID string `json:"id"`
		}
		e.do("GET", "/v1/ssh-keys", nil, &keys, "")
		var inst struct {
			ID string `json:"id"`
		}
		if s := e.do("POST", "/v1/instances", map[string]string{"ssh_key_id": keys[0].ID, "name": "demo-2"}, &inst, ""); s != 201 {
			t.Fatalf("create: %d", s)
		}
		instance2 = inst.ID
		e.waitInstanceState(instance2, "RUNNING", 25*time.Second)
		var attempts int
		_ = e.st.Pool.QueryRow(ctx, `SELECT attempts FROM commands WHERE instance_id=$1 AND type='CREATE_VM'`, instance2).Scan(&attempts)
		if attempts != 2 {
			t.Fatalf("CREATE must have been delivered twice: attempts=%d", attempts)
		}
		// duplicate-result was a no-op: exactly one instance.running event.
		var running int
		_ = e.st.Pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE entity_id=$1 AND event_type='instance.running'`, instance2).Scan(&running)
		if running != 1 {
			t.Fatalf("first-result-wins violated: %d instance.running events", running)
		}
		if err := os.WriteFile(controlFile, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if s := e.do("DELETE", "/v1/instances/"+instance2, nil, nil, ""); s != 202 {
			t.Fatal("delete")
		}
		e.waitInstanceState(instance2, "DESTROYED", 15*time.Second)
	})

	t.Run("no_capacity_honest_failure", func(t *testing.T) {
		// J04: DRAINING host -> no placement -> honest FAILED(no_capacity) at the deadline.
		if s := e.do("PATCH", "/v1/admin/hosts/"+hostID, map[string]string{"status": "DRAINING"}, nil, ""); s != 200 {
			t.Fatal("PATCH DRAINING")
		}
		var keys []struct {
			ID string `json:"id"`
		}
		e.do("GET", "/v1/ssh-keys", nil, &keys, "")
		var inst struct {
			ID string `json:"id"`
		}
		if s := e.do("POST", "/v1/instances", map[string]string{"ssh_key_id": keys[0].ID, "name": "demo-3"}, &inst, ""); s != 201 {
			t.Fatal("create")
		}
		instance3 = inst.ID
		time.Sleep(800 * time.Millisecond)
		e.sql(`UPDATE instances SET requeue_deadline = now() - interval '1 minute' WHERE id=$1`, instance3)
		e.waitInstanceState(instance3, "FAILED", 10*time.Second)
		var msg string
		_ = e.st.Pool.QueryRow(ctx, `SELECT error_message FROM instances WHERE id=$1`, instance3).Scan(&msg)
		if msg != "no_capacity" {
			t.Fatalf("error_message: %s", msg)
		}
		// FAILED -> DELETE -> DESTROYED.
		if s := e.do("DELETE", "/v1/instances/"+instance3, nil, nil, ""); s != 202 {
			t.Fatal("delete FAILED instance")
		}
		e.waitInstanceState(instance3, "DESTROYED", 5*time.Second)
	})

	t.Run("revoke_token_fast", func(t *testing.T) {
		// R-18: immediate revoke regardless of instances; agent 401s next call.
		if s := e.do("POST", "/v1/admin/hosts/"+hostID+"/revoke-token", nil, nil, ""); s != 200 {
			t.Fatal("revoke")
		}
		var hash *string
		_ = e.st.Pool.QueryRow(ctx, `SELECT agent_token_hash FROM hosts WHERE id=$1`, hostID).Scan(&hash)
		if hash != nil {
			t.Fatal("agent_token_hash must be NULL after revoke")
		}
	})

	t.Run("constraint_proofs", func(t *testing.T) {
		// (a) one CURRENT image fleet-wide (R-10).
		if _, err := e.st.Pool.Exec(ctx, `INSERT INTO images (filename, sha256, status) VALUES ('second.qcow2','beef','CURRENT')`); err == nil {
			t.Fatal("second CURRENT image must violate images_one_current")
		}
		// (b) double port allocation on one host (§5.2 backstop).
		tx, _ := e.st.Pool.Begin(ctx)
		_, err := tx.Exec(ctx, `INSERT INTO instances (id, account_id, state, instance_type_id, ssh_public_key, host_id, ssh_port)
			VALUES (gen_random_uuid(), $1, 'RUNNING', 'rtx4090.1x', 'k', $2, 20777),
			       (gen_random_uuid(), $1, 'RUNNING', 'rtx4090.1x', 'k', $2, 20777)`, accountID, hostID)
		_ = tx.Rollback(ctx)
		if err == nil {
			t.Fatal("duplicate (host_id, ssh_port) must violate the partial unique")
		}
		// (c) two in-flight commands for one instance (§4.3).
		tx2, _ := e.st.Pool.Begin(ctx)
		_, err = tx2.Exec(ctx, `INSERT INTO commands (id, host_id, instance_id, type, payload, status, max_attempts)
			VALUES (gen_random_uuid(), $1, $2, 'REBOOT_VM', '{}', 'PENDING', 3),
			       (gen_random_uuid(), $1, $2, 'REBOOT_VM', '{}', 'PENDING', 3)`, hostID, instance1)
		_ = tx2.Rollback(ctx)
		if err == nil {
			t.Fatal("two in-flight commands must violate commands_one_in_flight")
		}
	})

	t.Run("auth_rate_limit", func(t *testing.T) {
		// 10/min/IP on /v1/auth/* -> 429 (run last: it poisons the window).
		got429 := false
		for i := 0; i < 12; i++ {
			s := e.do("POST", "/v1/auth/login", map[string]string{"email": "founder@e2e.test", "password": "wrong-password!"}, nil, "")
			if s == 429 {
				got429 = true
				break
			}
		}
		if !got429 {
			t.Fatal("rate limiter never returned 429")
		}
	})
}
