package e2e

import (
	"context"
	"testing"
	"time"
)

// Orchestrator engine e2e: the control plane assigns a self-serve host to a
// gateway + WG IP at register; a gateway enrols, polls its desired state
// (peers + DNAT) generation-gated, reports a renter connect/disconnect, and the
// renter sees the session with a real duration. Proves the encrypted-tunnel
// orchestration loop + the "hours connected" ledger, all over the real API.
func TestOrchestratorGatewayAndSessions(t *testing.T) {
	e := startEnv(t)
	ctx := context.Background()

	// Admin owner + a provisioned gateway.
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "orch@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup")
	}
	e.verifyLastEmail()
	e.sql(`UPDATE accounts SET is_admin=true, role='admin', instance_quota=5 WHERE email='orch@e2e.test'`)
	e.sql(`INSERT INTO images (filename, sha256, status) VALUES ('nodehive-ubuntu2404-nv550-v1.qcow2','deadbeef','CURRENT')`)
	var gw struct {
		GatewayID       string `json:"gateway_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/admin/gateways", map[string]string{"name": "gw-1", "public_host": "gw.nodehive.io"}, &gw, ""); s != 201 {
		t.Fatalf("create gateway: %d", s)
	}

	// A self-serve host enrols (real agent) — the orchestrator assigns it to the
	// gateway + a WG IP.
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "k", "public_key": validKey}, nil, ""); s != 201 {
		t.Fatal("key")
	}
	var keys []struct {
		ID string `json:"id"`
	}
	e.do("GET", "/v1/ssh-keys", nil, &keys, "")
	var hr struct {
		HostID          string `json:"host_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/hosts", map[string]string{"name": "orch-rig"}, &hr, ""); s != 201 {
		t.Fatal("host")
	}
	startMockAgent(t, e, hr.EnrollmentToken)
	waitHostHeartbeat(t, e, hr.HostID, 10*time.Second)

	var gwID, wgIP string
	_ = e.st.Pool.QueryRow(ctx, `SELECT gateway_id::text, wg_ip FROM hosts WHERE id=$1`, hr.HostID).Scan(&gwID, &wgIP)
	if gwID != gw.GatewayID || wgIP == "" {
		t.Fatalf("host must be assigned to the gateway + a WG IP: gw=%s ip=%s", gwID, wgIP)
	}

	// Approve ONLINE + run a real instance so a DNAT rule exists.
	if s := e.do("PATCH", "/v1/admin/hosts/"+hr.HostID, map[string]string{"status": "ONLINE"}, nil, ""); s != 200 {
		t.Fatal("online")
	}
	var class string
	_ = e.st.Pool.QueryRow(ctx, `SELECT instance_type_id FROM hosts WHERE id=$1`, hr.HostID).Scan(&class)
	var inst struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/instances", map[string]any{"ssh_key_id": keys[0].ID, "name": "orch-vm", "instance_type": class, "host_id": hr.HostID}, &inst, ""); s != 201 {
		t.Fatal("instance")
	}
	e.waitInstanceState(inst.ID, "RUNNING", 25*time.Second)
	var sshPort int
	_ = e.st.Pool.QueryRow(ctx, `SELECT ssh_port FROM instances WHERE id=$1`, inst.ID).Scan(&sshPort)

	// The gateway enrols and polls its desired state.
	var greg struct {
		GwToken string `json:"gw_token"`
	}
	if s := e.do("POST", "/gateway/register", map[string]string{"enrollment_token": gw.EnrollmentToken, "wg_pubkey": "gw-pub"}, &greg, ""); s != 200 {
		t.Fatalf("gateway register: %d", s)
	}
	tok := greg.GwToken
	var peers struct {
		Generation string `json:"generation"`
		Unchanged  bool   `json:"unchanged"`
		Peers      []struct {
			WGPubkey string `json:"wg_pubkey"`
			WGIP     string `json:"wg_ip"`
		} `json:"peers"`
		DNAT []struct {
			PublicPort int    `json:"public_port"`
			WGIP       string `json:"wg_ip"`
			DestPort   int    `json:"dest_port"`
		} `json:"dnat"`
	}
	if s := e.do("GET", "/gateway/peers", nil, &peers, tok); s != 200 {
		t.Fatalf("gateway peers: %d", s)
	}
	if len(peers.Peers) != 1 || peers.Peers[0].WGIP != wgIP {
		t.Fatalf("desired state must include the host peer: %+v", peers.Peers)
	}
	if len(peers.DNAT) != 1 || peers.DNAT[0].PublicPort != sshPort || peers.DNAT[0].WGIP != wgIP {
		t.Fatalf("desired state must DNAT the instance port -> host WG IP: %+v", peers.DNAT)
	}
	// Generation gate: polling with the same generation returns unchanged (cheap).
	var again struct {
		Unchanged bool `json:"unchanged"`
	}
	e.do("GET", "/gateway/peers?generation="+peers.Generation, nil, &again, tok)
	if !again.Unchanged {
		t.Fatal("re-poll with the same generation must be unchanged (steady-state cheap)")
	}

	// The gateway reports a renter connect, then disconnect.
	openAt := time.Now().UTC().Add(-30 * time.Second).Format(time.RFC3339)
	closeAt := time.Now().UTC().Format(time.RFC3339)
	e.do("POST", "/gateway/connections", map[string]any{"events": []map[string]any{
		{"event": "open", "public_port": sshPort, "src_ip": "203.0.113.7", "at": openAt},
	}}, nil, tok)
	// While open, the renter sees an active session.
	var sess struct {
		TotalConnectedSeconds int64 `json:"total_connected_seconds"`
		Sessions              []struct {
			DurationSeconds int64 `json:"duration_seconds"`
			Active          bool  `json:"active"`
		} `json:"sessions"`
	}
	e.do("GET", "/v1/instances/"+inst.ID+"/sessions", nil, &sess, "")
	if len(sess.Sessions) != 1 || !sess.Sessions[0].Active {
		t.Fatalf("open session must show active: %+v", sess)
	}
	// Close it; the session now has a bounded duration and is not active.
	e.do("POST", "/gateway/connections", map[string]any{"events": []map[string]any{
		{"event": "close", "public_port": sshPort, "at": closeAt, "bytes_in": 1000, "bytes_out": 2000},
	}}, nil, tok)
	e.do("GET", "/v1/instances/"+inst.ID+"/sessions", nil, &sess, "")
	if len(sess.Sessions) != 1 || sess.Sessions[0].Active {
		t.Fatalf("closed session must not be active: %+v", sess)
	}
	if sess.Sessions[0].DurationSeconds < 25 || sess.Sessions[0].DurationSeconds > 35 {
		t.Fatalf("duration ~30s expected, got %d", sess.Sessions[0].DurationSeconds)
	}
	if sess.TotalConnectedSeconds < 25 {
		t.Fatalf("total connected seconds must accumulate: %d", sess.TotalConnectedSeconds)
	}

	// A stranger cannot read the sessions.
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "nosy@e2e.test", "password": "a-very-long-password"}, nil, ""); s != 201 {
		t.Fatal("signup nosy")
	}
	e.verifyLastEmail()
	if s := e.do("GET", "/v1/instances/"+inst.ID+"/sessions", nil, nil, ""); s != 404 {
		t.Fatalf("stranger must not read sessions: %d", s)
	}
}
