package server

import (
	"net/http"

	"nodehive/controlplane/internal/httpx"
)

// GET /v1/me — session probe for the console SPA. Anonymous callers get 200
// {"authenticated": false} (not 401) so the client-side auth check is quiet.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p, ok := s.resolvePrincipal(r)
	if !ok {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	var email string
	_ = s.st.Pool.QueryRow(r.Context(), `SELECT email::text FROM accounts WHERE id=$1`, p.AccountID).Scan(&email)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"authenticated":  true,
		"account_id":     p.AccountID,
		"email":          email,
		"is_admin":       p.IsAdmin,
		"role":           p.Role,
		"email_verified": p.EmailVerified,
	})
}
