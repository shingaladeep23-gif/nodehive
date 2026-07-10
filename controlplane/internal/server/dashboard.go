// Dashboard (§2.8): server-rendered HTML on the same origin as /v1 (R-29),
// html/template auto-escaping + strict CSP (R-37), one classless CSS framework,
// minimal JS. Pages are read-only renders; every mutation goes from the browser
// to the existing /v1 JSON handlers, so FSM/validation logic stays
// single-sourced. Pages are session-cookie-scoped (API keys are for /v1).
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/domain"
)

//go:embed templates/*.html
var tmplFS embed.FS

//go:embed static
var staticFS embed.FS

// pages: each page template is parsed together with the layout into its own
// *template.Template (clone-per-page), so per-page "content" blocks never
// collide. Parsed at init: a bad template fails fast at startup, not per
// request.
var pages = func() map[string]*template.Template {
	base := template.Must(template.ParseFS(tmplFS, "templates/layout.html"))
	names, err := fs.Glob(tmplFS, "templates/*.html")
	if err != nil {
		panic(err)
	}
	m := map[string]*template.Template{}
	for _, n := range names {
		if strings.HasSuffix(n, "layout.html") {
			continue
		}
		key := strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")
		m[key] = template.Must(template.Must(base.Clone()).ParseFS(tmplFS, n))
	}
	return m
}()

type pageData struct {
	Title         string
	LoggedIn      bool
	IsAdmin       bool
	EmailVerified bool
	Flash         string
	Poll          int // seconds; 0 = no polling
	Data          any
}

func (s *Server) renderPage(w http.ResponseWriter, page string, d pageData) {
	t, ok := pages[page]
	if !ok {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy",
		"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; frame-ancestors 'none'; form-action 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if err := t.ExecuteTemplate(w, "layout", d); err != nil {
		// Headers are already out; nothing safe to add.
		return
	}
}

// page wraps common fields from the (optional) principal.
func (s *Server) page(r *http.Request, title string) pageData {
	p, ok := s.resolvePrincipal(r)
	return pageData{
		Title:         title,
		LoggedIn:      ok,
		IsAdmin:       ok && p.IsAdmin,
		EmailVerified: ok && p.EmailVerified,
		Flash:         flashText(r.URL.Query().Get("flash")),
	}
}

// flashText whitelists flash keys — never reflect request text into the page.
func flashText(key string) string {
	switch key {
	case "reboot":
		return "Reboot requested. The VM will be back shortly — SSH is usually available again well under 4 minutes."
	case "deleted":
		return "Instance deletion is underway."
	}
	return ""
}

// requirePageCustomer redirects anonymous browsers to /signin (pages redirect;
// /v1 returns 401 JSON — different consumers).
func (s *Server) requirePageCustomer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.resolvePrincipal(r)
		if !ok {
			http.Redirect(w, r, "/signin", http.StatusSeeOther)
			return
		}
		next(w, r.WithContext(withPrincipal(r, p)))
	}
}

func (s *Server) requirePageAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.requirePageCustomer(func(w http.ResponseWriter, r *http.Request) {
		if !principalFrom(r).IsAdmin {
			http.NotFound(w, r) // admin surface is not advertised to customers
			return
		}
		next(w, r)
	})
}

// ---- pages ----

func (s *Server) handlePageRoot(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.resolvePrincipal(r); ok {
		http.Redirect(w, r, "/instances", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/signin", http.StatusSeeOther)
}

func (s *Server) handlePageSignin(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.resolvePrincipal(r); ok {
		http.Redirect(w, r, "/instances", http.StatusSeeOther)
		return
	}
	s.renderPage(w, "signin", s.page(r, "Sign in"))
}

func (s *Server) handlePageSignup(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.resolvePrincipal(r); ok {
		http.Redirect(w, r, "/instances", http.StatusSeeOther)
		return
	}
	s.renderPage(w, "signup", s.page(r, "Sign up"))
}

// GET /verify-email?token= — the HTML landing for the emailed link; consumes
// the same single-use token as the /v1 endpoint.
func (s *Server) handlePageVerifyEmail(w http.ResponseWriter, r *http.Request) {
	verified := false
	if tok := r.URL.Query().Get("token"); tok != "" {
		ok, err := s.verifyEmailToken(r.Context(), tok)
		verified = err == nil && ok
	}
	d := s.page(r, "Email verification")
	if verified {
		d.EmailVerified = true
	}
	d.Data = struct{ Verified bool }{verified}
	s.renderPage(w, "verify_email", d)
}

type instanceRow struct {
	ID, ShortID, Name, State, Type, Age string
	SSHPort                             *int
	ShowUnreachable                     bool
}

func (s *Server) handlePageInstances(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	rows, err := s.st.Pool.Query(r.Context(), `SELECT i.id::text, i.name, i.state, i.instance_type_id,
		i.ssh_port, i.created_at, i.host_id IS NOT NULL, h.last_heartbeat_at, h.wg_handshake_age_s
		FROM instances i LEFT JOIN hosts h ON h.id = i.host_id
		WHERE i.account_id=$1 ORDER BY i.created_at DESC LIMIT 100`, p.AccountID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	now := time.Now().UTC()
	var out []instanceRow
	for rows.Next() {
		var row instanceRow
		var name *string
		var created time.Time
		var hasHost bool
		var hb *time.Time
		var wg *int
		if err := rows.Scan(&row.ID, &name, &row.State, &row.Type, &row.SSHPort, &created, &hasHost, &hb, &wg); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if name != nil {
			row.Name = *name
		}
		row.ShortID = shortID(row.ID)
		row.Age = ageStr(now.Sub(created))
		row.ShowUnreachable = hasHost && activeState(row.State) && !domain.HostReachable(hb, wg, now)
		out = append(out, row)
	}
	d := s.page(r, "Instances")
	d.Data = struct{ Rows []instanceRow }{out}
	s.renderPage(w, "instances_list", d)
}

func (s *Server) handlePageInstanceNew(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	type typeRow struct {
		ID, GPUModel  string
		VCPUs, DiskGB int
		RAMGB         int
		PriceUSDHour  float64
		Available     int
	}
	type keyRow struct{ ID, Name string }
	var types []typeRow
	rows, err := s.st.Pool.Query(r.Context(), `SELECT t.id, t.gpu_model, t.vcpus, t.ram_mb, t.disk_gb, t.price_usd_hour,
		COALESCE((SELECT count(*) FROM gpus g JOIN hosts h ON h.id = g.host_id
		  WHERE g.status='AVAILABLE' AND h.status='ONLINE' AND h.instance_type_id = t.id
		    AND h.last_heartbeat_at > now() - interval '60 seconds'), 0)
		FROM instance_types t ORDER BY t.id`)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	for rows.Next() {
		var t typeRow
		var ramMB int
		if err := rows.Scan(&t.ID, &t.GPUModel, &t.VCPUs, &ramMB, &t.DiskGB, &t.PriceUSDHour, &t.Available); err != nil {
			rows.Close()
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		t.RAMGB = ramMB / 1024
		types = append(types, t)
	}
	rows.Close()
	var keys []keyRow
	krows, err := s.st.Pool.Query(r.Context(),
		`SELECT id::text, name FROM ssh_keys WHERE account_id=$1 ORDER BY created_at`, p.AccountID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	for krows.Next() {
		var k keyRow
		if err := krows.Scan(&k.ID, &k.Name); err != nil {
			krows.Close()
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		keys = append(keys, k)
	}
	krows.Close()
	d := s.page(r, "Create instance")
	d.Data = struct {
		Types      []typeRow
		Keys       []keyRow
		DataDiskGB int // fleet data-volume default (Δ2); 0 hides the copy
	}{types, keys, s.sched.DataVolumeGB()}
	s.renderPage(w, "instance_new", d)
}

func (s *Server) handlePageInstanceDetail(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	var (
		name, errMsg  *string
		state, typeID string
		port          *int
		fps           []byte
		created       time.Time
		hasHost       bool
		hb            *time.Time
		wg            *int
	)
	var dataDisk *int
	err := s.st.Pool.QueryRow(r.Context(), `SELECT i.name, i.state, i.error_message, i.instance_type_id,
		i.ssh_port, i.host_key_fingerprints, i.created_at, i.host_id IS NOT NULL, i.data_disk_gb,
		h.last_heartbeat_at, h.wg_handshake_age_s
		FROM instances i LEFT JOIN hosts h ON h.id = i.host_id
		WHERE i.id=$1 AND i.account_id=$2`, id, p.AccountID).
		Scan(&name, &state, &errMsg, &typeID, &port, &fps, &created, &hasHost, &dataDisk, &hb, &wg)
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	now := time.Now().UTC()
	var fingerprints []string
	if len(fps) > 0 {
		_ = json.Unmarshal(fps, &fingerprints)
	}
	sshCommand := ""
	if state == domain.StateRunning && port != nil {
		sshCommand = fmt.Sprintf("ssh ubuntu@%s -p %d", s.cfg.GatewayHost, *port)
	}
	transitional := state == domain.StateRequested || state == domain.StateScheduled ||
		state == domain.StateProvisioning || state == domain.StateDeleting
	det := struct {
		ID, ShortID, Name, State, Type, Age string
		ErrorMessage, SSHCommand            string
		Fingerprints                        []string
		ShowUnreachable, Transitional       bool
		CanReboot, CanDelete                bool
		ConfirmWord                         string
		DataDiskGB                          int // stamped size (Δ2); 0 hides the copy
	}{
		ID: id, ShortID: shortID(id), State: state, Type: typeID,
		Age:          ageStr(now.Sub(created)),
		SSHCommand:   sshCommand,
		Fingerprints: fingerprints,
		ShowUnreachable: hasHost && activeState(state) &&
			!domain.HostReachable(hb, wg, now),
		Transitional: transitional,
		CanReboot:    state == domain.StateRunning,
		CanDelete:    state != domain.StateDestroyed,
	}
	if dataDisk != nil {
		det.DataDiskGB = *dataDisk
	}
	if name != nil {
		det.Name = *name
	}
	if errMsg != nil {
		det.ErrorMessage = *errMsg
	}
	det.ConfirmWord = det.Name
	if det.ConfirmWord == "" {
		det.ConfirmWord = det.ShortID
	}
	d := s.page(r, "Instance "+det.ConfirmWord)
	switch {
	case transitional:
		d.Poll = 5
	case state == domain.StateRunning:
		d.Poll = 60
	}
	d.Data = det
	s.renderPage(w, "instance_detail", d)
}

// GET /activate — the device-authorization approval page (M4A-3): the signed-
// in user types the pairing code their host app displayed.
func (s *Server) handlePageActivate(w http.ResponseWriter, r *http.Request) {
	d := s.page(r, "Connect a device")
	d.Data = struct{ Done bool }{r.URL.Query().Get("done") == "1"}
	s.renderPage(w, "activate", d)
}

func (s *Server) handlePageSSHKeys(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	type row struct{ ID, Name, Fingerprint, Age string }
	rows, err := s.st.Pool.Query(r.Context(),
		`SELECT id::text, name, fingerprint, created_at FROM ssh_keys WHERE account_id=$1 ORDER BY created_at`, p.AccountID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	now := time.Now().UTC()
	var out []row
	for rows.Next() {
		var x row
		var created time.Time
		if err := rows.Scan(&x.ID, &x.Name, &x.Fingerprint, &created); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		x.Age = ageStr(now.Sub(created))
		out = append(out, x)
	}
	d := s.page(r, "SSH keys")
	d.Data = struct{ Rows []row }{out}
	s.renderPage(w, "ssh_keys", d)
}

func (s *Server) handlePageAPIKeys(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	type row struct{ ID, Name, Age, LastUsed string }
	rows, err := s.st.Pool.Query(r.Context(), `SELECT id::text, name, created_at, last_used_at
		FROM api_keys WHERE account_id=$1 AND revoked_at IS NULL ORDER BY created_at`, p.AccountID)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	now := time.Now().UTC()
	var out []row
	for rows.Next() {
		var x row
		var created time.Time
		var last *time.Time
		if err := rows.Scan(&x.ID, &x.Name, &created, &last); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		x.Age = ageStr(now.Sub(created))
		if last != nil {
			x.LastUsed = ageStr(now.Sub(*last))
		}
		out = append(out, x)
	}
	d := s.page(r, "API keys")
	d.Data = struct{ Rows []row }{out}
	s.renderPage(w, "api_keys", d)
}

// GET /admin/hosts — founder fleet view (G4 fields) + onboarding wizard.
func (s *Server) handlePageAdminHosts(w http.ResponseWriter, r *http.Request) {
	type hostRow struct {
		ID, Name, Status, Type, AgentVersion, AgentSHA string
		PortBlockStart, ActiveInstances                int
		DiskFree, DiskTotal, DiskBudget                int
		HeartbeatAge                                   string
		WGAge                                          *int
		ShowUnreachable                                bool
		GPUs, ImagesOK, PreflightErrors, Drift         []string
	}
	rows, err := s.st.Pool.Query(r.Context(), `SELECT h.id::text, h.name, h.status, h.instance_type_id,
		h.port_block_start, COALESCE(h.agent_version,''), COALESCE(h.agent_sha256,''),
		COALESCE(h.disk_free_gb,0)::int, COALESCE(h.disk_total_gb,0)::int, h.disk_budget_gb,
		h.last_heartbeat_at, h.wg_handshake_age_s,
		COALESCE(h.images_ok,'[]'::jsonb), COALESCE(h.preflight_errors,'[]'::jsonb), COALESCE(h.drift,'[]'::jsonb),
		(SELECT count(*) FROM instances i WHERE i.host_id=h.id AND i.state NOT IN ('DESTROYED','FAILED'))
		FROM hosts h ORDER BY h.created_at`)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	now := time.Now().UTC()
	var out []hostRow
	for rows.Next() {
		var x hostRow
		var hb *time.Time
		var imagesOK, preflight, drift []byte
		if err := rows.Scan(&x.ID, &x.Name, &x.Status, &x.Type, &x.PortBlockStart, &x.AgentVersion, &x.AgentSHA,
			&x.DiskFree, &x.DiskTotal, &x.DiskBudget, &hb, &x.WGAge,
			&imagesOK, &preflight, &drift, &x.ActiveInstances); err != nil {
			rows.Close()
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if hb != nil {
			x.HeartbeatAge = ageStr(now.Sub(*hb))
		}
		x.ShowUnreachable = (x.Status == "ONLINE" || x.Status == "DRAINING") &&
			!domain.HostReachable(hb, x.WGAge, now)
		_ = json.Unmarshal(imagesOK, &x.ImagesOK)
		_ = json.Unmarshal(preflight, &x.PreflightErrors)
		var driftObjs []map[string]any
		_ = json.Unmarshal(drift, &driftObjs)
		for _, obj := range driftObjs {
			kind, _ := obj["kind"].(string)
			if inst, ok := obj["instance_id"].(string); ok && inst != "" {
				kind += " (" + shortID(inst) + ")"
			}
			x.Drift = append(x.Drift, kind)
		}
		out = append(out, x)
	}
	rows.Close()

	grows, err := s.st.Pool.Query(r.Context(),
		`SELECT host_id::text, pci_address, model, status FROM gpus ORDER BY host_id, pci_address`)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	gpuByHost := map[string][]string{}
	for grows.Next() {
		var hostID, pci, model, status string
		if err := grows.Scan(&hostID, &pci, &model, &status); err != nil {
			grows.Close()
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		gpuByHost[hostID] = append(gpuByHost[hostID], fmt.Sprintf("%s · %s · %s", pci, model, status))
	}
	grows.Close()
	for i := range out {
		out[i].GPUs = gpuByHost[out[i].ID]
	}

	type typeRow struct{ ID string }
	var types []typeRow
	trows, err := s.st.Pool.Query(r.Context(), `SELECT id FROM instance_types ORDER BY id`)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	for trows.Next() {
		var t typeRow
		if err := trows.Scan(&t.ID); err != nil {
			trows.Close()
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		types = append(types, t)
	}
	trows.Close()

	d := s.page(r, "Hosts")
	d.Data = struct {
		Rows  []hostRow
		Types []typeRow
	}{out, types}
	s.renderPage(w, "admin_hosts", d)
}

// ---- helpers ----

func shortID(id string) string {
	clean := strings.ReplaceAll(id, "-", "")
	if len(clean) > 8 {
		clean = clean[:8]
	}
	return "nh-" + clean
}

// ageStr renders created-at AGE (never "uptime" — R-27).
func ageStr(d time.Duration) string {
	if d < time.Minute {
		return "moments"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 48*time.Hour {
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// activeState: states where a host is attached and reachability matters.
func activeState(state string) bool {
	switch state {
	case domain.StateProvisioning, domain.StateRunning, domain.StateDeleting:
		return true
	}
	return false
}

func withPrincipal(r *http.Request, p principal) context.Context {
	return context.WithValue(r.Context(), principalKey, p)
}

// cacheStatic: embedded assets are immutable per binary; short cache is safe.
func cacheStatic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
