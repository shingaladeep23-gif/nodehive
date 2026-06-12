package server

import (
	"net/http"
	"strings"
	"time"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

// POST /v1/api-keys — SESSION ONLY (blocks key->key escalation); token shown once.
func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if p.ViaAPIKey {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "API keys can only be created with a dashboard session")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = httpx.DecodeJSON(r, &req)
	if req.Name == "" {
		req.Name = "default"
	}
	id := auth.NewUUIDv7()
	tok, tokHash := auth.MintToken(auth.PrefixAPIKey)
	if _, err := s.st.Pool.Exec(r.Context(),
		`INSERT INTO api_keys (id, account_id, name, token_hash) VALUES ($1,$2,$3,$4)`,
		id, p.AccountID, req.Name, tokHash); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": id, "name": req.Name, "token": tok})
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	rows, err := s.st.Pool.Query(r.Context(),
		`SELECT id::text, name, last_used_at, created_at FROM api_keys
		 WHERE account_id=$1 AND revoked_at IS NULL ORDER BY created_at LIMIT 100`, p.AccountID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name string
		var lastUsed *time.Time
		var created time.Time
		if err := rows.Scan(&id, &name, &lastUsed, &created); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "last_used_at": lastUsed, "created_at": created})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteAPIKey(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	tag, err := s.st.Pool.Exec(r.Context(),
		`UPDATE api_keys SET revoked_at = now() WHERE id=$1 AND account_id=$2 AND revoked_at IS NULL`,
		r.PathValue("id"), p.AccountID)
	if err != nil || tag.RowsAffected() == 0 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "api key not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// POST /v1/ssh-keys — verified email required; H8 regex; max 5/account (R-19).
func (s *Server) handleCreateSSHKey(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if !p.EmailVerified {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeEmailUnverified, "verify your email address first")
		return
	}
	var req struct {
		Name      string `json:"name"`
		PublicKey string `json:"public_key"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	req.PublicKey = strings.TrimSpace(req.PublicKey)
	if !domain.ValidSSHKey(req.PublicKey) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidPublicKey,
			"public key must be a single line: ssh-ed25519, ssh-rsa, or ecdsa-sha2-*")
		return
	}
	fp, ok := domain.SSHKeyFingerprint(req.PublicKey)
	if !ok {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidPublicKey, "could not parse public key")
		return
	}
	var count int
	if err := s.st.Pool.QueryRow(r.Context(),
		`SELECT count(*) FROM ssh_keys WHERE account_id=$1`, p.AccountID).Scan(&count); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if count >= 5 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeTooManyKeys, "maximum of 5 SSH keys per account")
		return
	}
	if req.Name == "" {
		req.Name = "key-" + fp[len(fp)-6:]
	}
	id := auth.NewUUIDv7()
	_, err := s.st.Pool.Exec(r.Context(),
		`INSERT INTO ssh_keys (id, account_id, name, public_key, fingerprint) VALUES ($1,$2,$3,$4,$5)`,
		id, p.AccountID, req.Name, req.PublicKey, fp)
	if err != nil {
		if store.IsUniqueViolation(err, "ssh_keys_account_id_fingerprint_key") {
			httpx.WriteErr(w, http.StatusConflict, httpx.CodeDuplicateKey, "this key is already on your account")
			return
		}
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"id": id, "name": req.Name, "fingerprint": fp})
}

func (s *Server) handleListSSHKeys(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	rows, err := s.st.Pool.Query(r.Context(),
		`SELECT id::text, name, fingerprint, created_at FROM ssh_keys WHERE account_id=$1 ORDER BY created_at LIMIT 100`,
		p.AccountID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, fp string
		var created time.Time
		if err := rows.Scan(&id, &name, &fp, &created); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, map[string]any{"id": id, "name": name, "fingerprint": fp, "created_at": created})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// DELETE /v1/ssh-keys/:id — always allowed (instances snapshot key text).
func (s *Server) handleDeleteSSHKey(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	tag, err := s.st.Pool.Exec(r.Context(),
		`DELETE FROM ssh_keys WHERE id=$1 AND account_id=$2`, r.PathValue("id"), p.AccountID)
	if err != nil || tag.RowsAffected() == 0 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeSSHKeyNotFound, "ssh key not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
