// Customer + host + admin money endpoints (Phase 4). Everything reads records
// the metering engine materialized from the events ledger; these handlers never
// compute charges themselves. Nothing here moves real money — invoices/payouts
// are settled out of band until a payment/rail integration lands.
package server

import (
	"encoding/json"
	"net/http"
	"time"

	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/metering"
)

// GET /v1/billing — the renter's money view: invoices, current credit balance,
// month-to-date spend, and the cap.
func (s *Server) handleBilling(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	ctx := r.Context()

	var balance, mtd float64
	var cap *float64
	if err := s.st.Pool.QueryRow(ctx, `SELECT
		COALESCE((SELECT SUM(amount_usd) FROM account_credits WHERE account_id=$1),0)::float8,
		COALESCE((SELECT SUM(amount_usd) FROM usage_lines WHERE account_id=$1 AND period_start >= date_trunc('month', now())),0)::float8,
		(SELECT spend_cap_usd FROM accounts WHERE id=$1)`, p.AccountID).Scan(&balance, &mtd, &cap); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}

	rows, err := s.st.Pool.Query(ctx, `SELECT period_start, period_end, gross_usd::float8,
		credits_applied_usd::float8, net_usd::float8, status
		FROM invoices WHERE account_id=$1 ORDER BY period_start DESC LIMIT 26`, p.AccountID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	invoices := []map[string]any{}
	for rows.Next() {
		var ps, pe time.Time
		var gross, applied, net float64
		var status string
		if err := rows.Scan(&ps, &pe, &gross, &applied, &net, &status); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		invoices = append(invoices, map[string]any{
			"period_start": ps, "period_end": pe, "gross_usd": gross,
			"credits_applied_usd": applied, "net_usd": net, "status": status,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"credit_balance_usd": balance,
		"month_to_date_usd":  mtd,
		"spend_cap_usd":      cap,
		"invoices":           invoices,
		// PAY-1: top-up history lives on the same money surface, not beside it.
		// payments_enabled tells the console whether to offer the button at all
		// (false until the India entity and a Razorpay account exist).
		"payments":         s.paymentRows(r, p.AccountID),
		"payments_enabled": s.pay.Configured(),
		"topup_currency":   s.pay.Currency,
	})
}

// PUT /v1/billing/spend-cap — set or clear the monthly cap ({"cap_usd": n} or
// {"cap_usd": null}).
func (s *Server) handleSetSpendCap(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	var req struct {
		CapUSD *float64 `json:"cap_usd"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "cap_usd number or null")
		return
	}
	if req.CapUSD != nil && *req.CapUSD < 0 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "cap_usd must be >= 0")
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `UPDATE accounts SET spend_cap_usd=$2, updated_at=now() WHERE id=$1`,
		p.AccountID, req.CapUSD); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"spend_cap_usd": req.CapUSD})
}

// GET /v1/hosts/{id}/earnings — the host owner's earnings per week for one of
// their hosts. Account-scoped.
func (s *Server) handleHostEarnings(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	// Ownership check (404 for hosts you don't own — same as the host detail).
	var owned bool
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM hosts WHERE id=$1 AND account_id=$2)`,
		id, p.AccountID).Scan(&owned); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if !owned {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "host not found")
		return
	}
	rows, err := s.st.Pool.Query(r.Context(), `SELECT period_start, period_end, gpu_seconds,
		gross_usd::float8, host_share_usd::float8 FROM host_earnings
		WHERE host_id=$1 ORDER BY period_start DESC LIMIT 26`, id)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	weeks := []map[string]any{}
	var total float64
	for rows.Next() {
		var ps, pe time.Time
		var secs int64
		var gross, share float64
		if err := rows.Scan(&ps, &pe, &secs, &gross, &share); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		total += share
		weeks = append(weeks, map[string]any{
			"period_start": ps, "period_end": pe, "gpu_seconds": secs,
			"gross_usd": gross, "host_share_usd": share,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"host_id": id, "host_share_pct": metering.HostSharePct,
		"total_share_usd": total, "weeks": weeks,
	})
}

// PUT /v1/payout-account — set the rails-agnostic payout destination.
func (s *Server) handleSetPayoutAccount(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	var req struct {
		Method  string         `json:"method"`
		Details map[string]any `json:"details"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "method + details required")
		return
	}
	switch req.Method {
	case "razorpayx", "wise", "mor", "manual":
	default:
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "method must be razorpayx|wise|mor|manual")
		return
	}
	if len(req.Details) == 0 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "details required")
		return
	}
	dj, _ := json.Marshal(req.Details)
	if _, err := s.st.Pool.Exec(r.Context(), `INSERT INTO payout_accounts (account_id, method, details)
		VALUES ($1,$2,$3) ON CONFLICT (account_id) DO UPDATE SET method=EXCLUDED.method,
		details=EXCLUDED.details, verified_at=NULL, updated_at=now()`,
		p.AccountID, req.Method, dj); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"method": req.Method, "verified": false})
}

// GET /v1/payouts — the host owner's own payout records.
func (s *Server) handlePayouts(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	rows, err := s.st.Pool.Query(r.Context(), `SELECT period_start, period_end, amount_usd::float8, status, hold_reason, paid_at
		FROM payouts WHERE account_id=$1 ORDER BY period_start DESC LIMIT 26`, p.AccountID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var ps, pe time.Time
		var amount float64
		var status string
		var hold *string
		var paidAt *time.Time
		if err := rows.Scan(&ps, &pe, &amount, &status, &hold, &paidAt); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, map[string]any{
			"period_start": ps, "period_end": pe, "amount_usd": amount,
			"status": status, "hold_reason": hold, "paid_at": paidAt,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// POST /v1/admin/billing/run?period=YYYY-MM-DD — recompute usage + invoices +
// payouts for a week (founder shadow workflow).
//
// Guarded by the same per-period advisory lock the hourly ticker takes
// (metering.TryLockPeriod): without it, this endpoint and the scheduled run
// could interleave on the same period, invoicing a partially-recomputed
// usage_lines set — and since RunInvoices now writes debits to
// account_credits (BILL-1), an interleaved pair would race on WRITES to the
// money ledger, not just reads. Rather than block, a run already in progress
// is reported as such: the ticker self-heals next tick anyway.
func (s *Server) handleAdminBillingRun(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	ps := metering.WeekStart(now)
	if q := r.URL.Query().Get("period"); q != "" {
		t, err := time.Parse("2006-01-02", q)
		if err != nil {
			httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "period must be YYYY-MM-DD")
			return
		}
		ps = metering.WeekStart(t)
	}
	m := &metering.Meter{St: s.st}
	unlock, ok, err := m.TryLockPeriod(r.Context(), ps)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if !ok {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeBillingRunBusy,
			"a billing run for this period is already in progress; try again shortly")
		return
	}
	defer unlock()
	if err := m.RunPeriod(r.Context(), ps, now); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := m.RunInvoices(r.Context(), ps); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := m.RunPayouts(r.Context(), ps); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"period_start": ps, "status": "recomputed"})
}

// GET /v1/admin/payouts?period= — the payout run for a week (all accounts).
func (s *Server) handleAdminPayouts(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	ps := metering.WeekStart(now)
	if q := r.URL.Query().Get("period"); q != "" {
		if t, err := time.Parse("2006-01-02", q); err == nil {
			ps = metering.WeekStart(t)
		}
	}
	rows, err := s.st.Pool.Query(r.Context(), `SELECT po.account_id::text, a.email::text, po.amount_usd::float8,
		po.status, po.hold_reason, pa.method
		FROM payouts po JOIN accounts a ON a.id=po.account_id
		LEFT JOIN payout_accounts pa ON pa.account_id=po.account_id
		WHERE po.period_start=$1 ORDER BY po.amount_usd DESC`, ps)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	var total float64
	for rows.Next() {
		var acct, email, status string
		var amount float64
		var hold, method *string
		if err := rows.Scan(&acct, &email, &amount, &status, &hold, &method); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		total += amount
		out = append(out, map[string]any{
			"account_id": acct, "email": email, "amount_usd": amount,
			"status": status, "hold_reason": hold, "payout_method": method,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"period_start": ps, "total_usd": total, "payouts": out})
}

// POST /v1/admin/payouts/{id}/mark-paid — a rail worker records disbursement.
// (id here is account_id:period_start compound is overkill; use account_id and
// current period via query.) Kept minimal: marks the given account's period.
func (s *Server) handleAdminMarkPaid(w http.ResponseWriter, r *http.Request) {
	accountID := r.PathValue("id")
	ps := metering.WeekStart(time.Now().UTC())
	if q := r.URL.Query().Get("period"); q != "" {
		if t, err := time.Parse("2006-01-02", q); err == nil {
			ps = metering.WeekStart(t)
		}
	}
	tag, err := s.st.Pool.Exec(r.Context(), `UPDATE payouts SET status='PAID', paid_at=now()
		WHERE account_id=$1 AND period_start=$2 AND status IN ('PENDING','HELD')`, accountID, ps)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if tag.RowsAffected() != 1 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "no payable payout for that account+period")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "paid"})
}
