package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nodehive/mockhived"
)

// M4A-3 / HOST-1 self-serve host onboarding, end to end: a (non-admin)
// customer mints their own host + enrollment token, a real agent (mockhived)
// enrolls it to DRAINING, the owner sees it account-scoped, strangers don't,
// the quota caps flooding, the admin ONLINE flip is the approval gate that
// makes it serve a real instance, and retirement honors the guards.
func TestSelfServeHostOnboarding(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	signup := func(email string) {
		if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": email, "password": "a-very-long-password"}, nil, ""); s != 201 {
			t.Fatalf("signup %s: %d", email, s)
		}
		e.verifyLastEmail()
	}

	// The host owner (plain customer, never admin).
	signup("owner@e2e.test")
	e.sql(`INSERT INTO images (filename, sha256, status) VALUES ('nodehive-ubuntu2404-nv550-v1.qcow2','deadbeef','CURRENT')`)

	var hr struct {
		HostID          string `json:"host_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/hosts", map[string]string{"name": "owners-rig", "gpu_model": "RTX 4090"}, &hr, ""); s != 201 {
		t.Fatalf("self-serve create: %d", s)
	}
	if hr.EnrollmentToken == "" || hr.HostID == "" {
		t.Fatal("create must return host_id + one-time enrollment token")
	}
	// Server-side curation: the port block was allocated by the server.
	var blockStart int
	_ = e.st.Pool.QueryRow(ctx, `SELECT port_block_start FROM hosts WHERE id=$1`, hr.HostID).Scan(&blockStart)
	if blockStart < 20000 || blockStart%1000 != 0 {
		t.Fatalf("server-side port allocation broken: %d", blockStart)
	}

	// Quota (default 2): second host fine, third refused.
	if s := e.do("POST", "/v1/hosts", map[string]string{"name": "owners-rig-2"}, nil, ""); s != 201 {
		t.Fatal("second host within quota must be 201")
	}
	if s := e.do("POST", "/v1/hosts", map[string]string{"name": "owners-rig-3"}, nil, ""); s != 403 {
		t.Fatal("third host must hit quota_exceeded")
	}

	// The real agent enrolls with the customer-minted token -> DRAINING.
	stateDir := t.TempDir()
	controlFile := filepath.Join(stateDir, "control.ctl")
	if err := os.WriteFile(controlFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	actx, acancel := context.WithCancel(ctx)
	t.Cleanup(acancel)
	a := mockhived.New(mockhived.Config{
		APIURL: e.ts.URL, EnrollToken: hr.EnrollmentToken, ControlFile: controlFile,
		StateDir: stateDir, HeartbeatInterval: 250 * time.Millisecond, ExitFn: func(int) {},
	})
	go func() { _ = a.Run(actx) }()

	deadline := time.Now().Add(10 * time.Second)
	for {
		var hosts []hostView
		e.do("GET", "/v1/hosts", nil, &hosts, "")
		if len(hosts) == 2 && hosts[0].Status == "DRAINING" && hosts[0].LastHeartbeat != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("self-serve host never reached DRAINING with a heartbeat: %+v", hosts)
		}
		time.Sleep(150 * time.Millisecond)
	}

	// Account scoping: a stranger sees nothing and cannot read or retire it.
	signup("stranger@e2e.test")
	var strangerHosts []hostView
	e.do("GET", "/v1/hosts", nil, &strangerHosts, "")
	if len(strangerHosts) != 0 {
		t.Fatalf("stranger must see no hosts, got %d", len(strangerHosts))
	}
	if s := e.do("GET", "/v1/hosts/"+hr.HostID, nil, nil, ""); s != 404 {
		t.Fatalf("stranger GET must 404, got %d", s)
	}
	if s := e.do("DELETE", "/v1/hosts/"+hr.HostID, nil, nil, ""); s != 404 {
		t.Fatalf("stranger DELETE must 404, got %d", s)
	}

	// Approval gate + serving: back as the owner's admin-elevated session the
	// founder flips ONLINE (the approval act); the host then serves a renter.
	if s := e.do("POST", "/v1/auth/login", map[string]string{"email": "owner@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 200 {
		t.Fatal("owner re-login")
	}
	e.sql(`UPDATE accounts SET is_admin=true, instance_quota=5 WHERE email='owner@e2e.test'`)
	if s := e.do("PATCH", "/v1/admin/hosts/"+hr.HostID, map[string]string{"status": "ONLINE"}, nil, ""); s != 200 {
		t.Fatal("approval flip (PATCH ONLINE)")
	}
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "k", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatal("add key")
	}
	var keys []struct {
		ID string `json:"id"`
	}
	e.do("GET", "/v1/ssh-keys", nil, &keys, "")
	// Rent the class the host was auto-assigned from its reported GPU (REN-6).
	var class string
	_ = e.st.Pool.QueryRow(ctx, `SELECT instance_type_id FROM hosts WHERE id=$1`, hr.HostID).Scan(&class)
	var inst struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/instances", map[string]string{"ssh_key_id": keys[0].ID, "name": "on-selfserve", "instance_type": class}, &inst, ""); s != 201 {
		t.Fatal("create instance")
	}
	e.waitInstanceState(inst.ID, "RUNNING", 25*time.Second)

	// Retire guards: active instance blocks; ONLINE blocks even when empty.
	if s := e.do("DELETE", "/v1/hosts/"+hr.HostID, nil, nil, ""); s != 409 {
		t.Fatal("retire with active instance must 409")
	}
	if s := e.do("DELETE", "/v1/instances/"+inst.ID, nil, nil, ""); s != 202 {
		t.Fatal("delete instance")
	}
	e.waitInstanceState(inst.ID, "DESTROYED", 15*time.Second)
	if s := e.do("DELETE", "/v1/hosts/"+hr.HostID, nil, nil, ""); s != 409 {
		t.Fatal("retiring an ONLINE host must 409 (drain first)")
	}
	if s := e.do("PATCH", "/v1/admin/hosts/"+hr.HostID, map[string]string{"status": "DRAINING"}, nil, ""); s != 200 {
		t.Fatal("drain")
	}
	if s := e.do("DELETE", "/v1/hosts/"+hr.HostID, nil, nil, ""); s != 200 {
		t.Fatal("retire drained host")
	}
	var tokHash *string
	var status string
	_ = e.st.Pool.QueryRow(ctx, `SELECT agent_token_hash, status FROM hosts WHERE id=$1`, hr.HostID).Scan(&tokHash, &status)
	if status != "RETIRED" || tokHash != nil {
		t.Fatalf("retire must revoke credentials: status=%s hash-nil=%v", status, tokHash == nil)
	}
}

// M4A-3 device authorization: start -> pending poll -> browser approve ->
// the poll mints an nh_live_ key exactly once, and that key works.
func TestDeviceAuthorizationFlow(t *testing.T) {
	e := startEnv(t)

	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "dev@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()

	var start struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		Interval   int    `json:"interval"`
	}
	if s := e.do("POST", "/v1/auth/device/start", nil, &start, ""); s != 201 {
		t.Fatal("device start")
	}
	if start.UserCode == "" || start.DeviceCode == "" || start.Interval < 5 {
		t.Fatalf("start shape: %+v", start)
	}

	// Pending before approval.
	poll := map[string]string{"device_code": start.DeviceCode}
	if s := e.do("POST", "/v1/auth/device/token", poll, nil, ""); s != 202 {
		t.Fatal("pre-approval poll must be 202 pending")
	}
	// Approve in the browser session (the /activate page's API call).
	if s := e.do("POST", "/v1/auth/device/approve", map[string]string{"user_code": start.UserCode}, nil, ""); s != 200 {
		t.Fatal("approve")
	}
	var tok struct {
		Token string `json:"token"`
	}
	if s := e.do("POST", "/v1/auth/device/token", poll, &tok, ""); s != 200 {
		t.Fatal("post-approval poll must mint")
	}
	if len(tok.Token) < 10 || tok.Token[:8] != "nh_live_" {
		t.Fatalf("minted token shape: %q", tok.Token)
	}
	// Exactly once: the second poll is 410.
	if s := e.do("POST", "/v1/auth/device/token", poll, nil, ""); s != 410 {
		t.Fatal("re-poll after mint must be 410")
	}
	// The minted key authenticates (bearer, no cookies).
	var hosts []hostView
	if s := e.do("GET", "/v1/hosts", nil, &hosts, tok.Token); s != 200 {
		t.Fatal("minted key must authenticate /v1/hosts")
	}
	// A bogus code approval fails closed.
	if s := e.do("POST", "/v1/auth/device/approve", map[string]string{"user_code": "ZZZZ-ZZZZ"}, nil, ""); s != 404 {
		t.Fatal("unknown user_code must 404")
	}
}

// REN-6 dynamic catalog: a self-serve host is auto-classed from the GPU its
// agent reports (mockhived reports "RTX 4090 24GB" -> rtx4090.24g), while a
// curated/admin host keeps the founder-chosen class.
func TestDynamicCatalogClassing(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	// Self-serve host.
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "cat@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()
	var hr struct {
		HostID          string `json:"host_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/hosts", map[string]string{"name": "auto-classed"}, &hr, ""); s != 201 {
		t.Fatalf("self-serve host: %d", s)
	}
	startMockAgent(t, e, hr.EnrollmentToken)
	waitHostHeartbeat(t, e, hr.HostID, 10*time.Second)

	var class string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_ = e.st.Pool.QueryRow(ctx, `SELECT instance_type_id FROM hosts WHERE id=$1`, hr.HostID).Scan(&class)
		if class == "rtx4090.24g" {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if class != "rtx4090.24g" {
		t.Fatalf("self-serve host must be auto-classed from its GPU to rtx4090.24g, got %q", class)
	}

	// Curated/admin host with the same reported GPU keeps its founder class.
	e.sql(`UPDATE accounts SET is_admin=true WHERE email='cat@e2e.test'`)
	var ar struct {
		HostID          string `json:"host_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/admin/hosts", map[string]any{
		"name": "curated", "instance_type": "rtx4090.1x", "port_block_start": 30000, "disk_budget_gb": 500,
	}, &ar, ""); s != 201 {
		t.Fatalf("admin host: %d", s)
	}
	startMockAgent(t, e, ar.EnrollmentToken)
	waitHostHeartbeat(t, e, ar.HostID, 10*time.Second)
	var curatedClass string
	_ = e.st.Pool.QueryRow(ctx, `SELECT instance_type_id FROM hosts WHERE id=$1`, ar.HostID).Scan(&curatedClass)
	if curatedClass != "rtx4090.1x" {
		t.Fatalf("curated host must keep the founder-chosen class, got %q", curatedClass)
	}
}
