// Package sep24 implements the SEP-24 hosted (interactive) deposit and
// withdrawal API for the mock anchor. Each transaction walks the status flow
// defined by the active scenario, so a wallet can observe a real multi-step
// deposit — or any failure variant — without moving a cent.
package sep24

import (
	"net/http"
	"strconv"
	"time"

	"github.com/anchormock/server/internal/authctx"
	"github.com/anchormock/server/internal/httpx"
	"github.com/anchormock/server/internal/scenario"
	"github.com/anchormock/server/internal/store"
)

// ScenarioFunc returns the active scenario.
type ScenarioFunc func() scenario.Scenario

// Config configures the SEP-24 handlers.
type Config struct {
	BaseURL               string
	AssetCode             string
	AssetIssuer           string
	WithdrawAnchorAccount string
	FeeFixed              string
}

// Handlers serves the SEP-24 endpoints.
type Handlers struct {
	store  *store.Store
	active ScenarioFunc
	cfg    Config
}

// New builds the SEP-24 handlers.
func New(s *store.Store, active ScenarioFunc, cfg Config) *Handlers {
	if cfg.FeeFixed == "" {
		cfg.FeeFixed = "1.0000000"
	}
	return &Handlers{store: s, active: active, cfg: cfg}
}

// Info handles GET /info, advertising the single test asset for deposit and
// withdrawal.
func (h *Handlers) Info(w http.ResponseWriter, _ *http.Request) {
	asset := map[string]any{
		"enabled":    true,
		"fee_fixed":  mustFloat(h.cfg.FeeFixed),
		"min_amount": 0,
		"max_amount": 1000000,
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"deposit":  map[string]any{h.cfg.AssetCode: asset},
		"withdraw": map[string]any{h.cfg.AssetCode: asset},
		"fee":      map[string]any{"enabled": true},
		"features": map[string]any{"account_creation": false, "claimable_balances": false},
	})
}

// DepositInteractive handles POST /transactions/deposit/interactive.
func (h *Handlers) DepositInteractive(w http.ResponseWriter, r *http.Request) {
	h.interactive(w, r, store.Deposit)
}

// WithdrawInteractive handles POST /transactions/withdraw/interactive.
func (h *Handlers) WithdrawInteractive(w http.ResponseWriter, r *http.Request) {
	h.interactive(w, r, store.Withdraw)
}

func (h *Handlers) interactive(w http.ResponseWriter, r *http.Request, kind store.Kind) {
	if err := r.ParseForm(); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid form body")
		return
	}
	account := r.PostForm.Get("account")
	if account == "" {
		account = authctx.Account(r.Context())
	}
	if account == "" {
		httpx.WriteError(w, http.StatusBadRequest, "missing account")
		return
	}
	amount := r.PostForm.Get("amount")

	sc := h.active()
	flow := sc.Deposit
	if kind == store.Withdraw {
		flow = sc.Withdraw
	}

	nt := store.NewTransaction{
		Kind:               kind,
		Amount:             amount,
		Asset:              h.cfg.AssetCode,
		Account:            account,
		Statuses:           flow.Statuses,
		AutoAdvanceSeconds: flow.AutoAdvanceSeconds,
	}
	if kind == store.Withdraw {
		nt.WithdrawAnchorAccount = h.cfg.WithdrawAnchorAccount
		nt.WithdrawMemo = "mock-withdraw"
	}
	t := h.store.CreateTransaction(nt)

	httpx.WriteJSON(w, http.StatusOK, map[string]string{
		"type": "interactive_customer_info_needed",
		"url":  h.cfg.BaseURL + "/sep24/interactive?transaction_id=" + t.ID,
		"id":   t.ID,
	})
}

// Transaction handles GET /transaction?id=...
func (h *Handlers) Transaction(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		httpx.WriteError(w, http.StatusBadRequest, "missing id")
		return
	}
	t, ok := h.store.Transaction(id)
	if !ok {
		httpx.WriteError(w, http.StatusNotFound, "transaction not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"transaction": h.txnJSON(t)})
}

// Transactions handles GET /transactions?asset_code=...&account=...
func (h *Handlers) Transactions(w http.ResponseWriter, r *http.Request) {
	account := r.URL.Query().Get("account")
	if account == "" {
		account = authctx.Account(r.Context())
	}
	txns := h.store.Transactions(account)
	out := make([]map[string]any, 0, len(txns))
	for _, t := range txns {
		out = append(out, h.txnJSON(t))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"transactions": out})
}

// Interactive serves the stub interactive page a wallet would open in a webview.
func (h *Handlers) Interactive(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("transaction_id")
	status := "unknown"
	if t, ok := h.store.Transaction(id); ok {
		status = t.Status()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte("<!doctype html><title>AnchorMock</title>" +
		"<h1>Mock interactive flow</h1>" +
		"<p>Transaction <code>" + id + "</code> status: <strong>" + status + "</strong></p>" +
		"<p>This is a mock anchor. The transaction advances per the active scenario.</p>"))
}

func (h *Handlers) txnJSON(t *store.Transaction) map[string]any {
	amountIn := t.Amount
	m := map[string]any{
		"id":            t.ID,
		"kind":          string(t.Kind),
		"status":        t.Status(),
		"amount_in":     amountIn,
		"amount_out":    amountOut(amountIn, h.cfg.FeeFixed),
		"amount_fee":    h.cfg.FeeFixed,
		"started_at":    t.StartedAt.UTC().Format(time.RFC3339),
		"more_info_url": h.cfg.BaseURL + "/sep24/interactive?transaction_id=" + t.ID,
		"from":          t.Account,
	}
	if t.Kind == store.Withdraw {
		m["withdraw_anchor_account"] = t.WithdrawAnchorAccount
		m["withdraw_memo"] = t.WithdrawMemo
		m["withdraw_memo_type"] = "text"
	}
	if t.Status() == "completed" {
		m["completed_at"] = time.Now().UTC().Format(time.RFC3339)
	}
	return m
}

func mustFloat(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func amountOut(in, fee string) string {
	fin, err1 := strconv.ParseFloat(in, 64)
	ffee, err2 := strconv.ParseFloat(fee, 64)
	if err1 != nil || err2 != nil {
		return in
	}
	out := fin - ffee
	if out < 0 {
		out = 0
	}
	return strconv.FormatFloat(out, 'f', 7, 64)
}
