// Package sep12 implements the SEP-12 KYC customer API for the mock anchor.
// The reported customer status is driven entirely by the active scenario, so a
// client can be walked through ACCEPTED, PROCESSING, NEEDS_INFO and REJECTED
// without any real identity checks.
package sep12

import (
	"net/http"

	"github.com/anchormock/server/internal/authctx"
	"github.com/anchormock/server/internal/httpx"
	"github.com/anchormock/server/internal/scenario"
	"github.com/anchormock/server/internal/store"
)

// KYCFunc returns the active scenario's KYC configuration.
type KYCFunc func() scenario.KYC

// Handlers serves the SEP-12 endpoints.
type Handlers struct {
	store *store.Store
	kyc   KYCFunc
}

// New builds the SEP-12 handlers.
func New(s *store.Store, kyc KYCFunc) *Handlers {
	return &Handlers{store: s, kyc: kyc}
}

type customerResponse struct {
	ID     string               `json:"id"`
	Status string               `json:"status"`
	Fields map[string]fieldSpec `json:"fields,omitempty"`
}

type fieldSpec struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

// GetCustomer handles GET /customer, reporting the scenario-driven status.
func (h *Handlers) GetCustomer(w http.ResponseWriter, r *http.Request) {
	account := r.URL.Query().Get("account")
	if account == "" {
		account = authctx.Account(r.Context())
	}
	if account == "" {
		httpx.WriteError(w, http.StatusBadRequest, "missing account")
		return
	}
	memo := r.URL.Query().Get("memo")
	c := h.store.UpsertCustomer(account, memo)

	kyc := h.kyc()
	resp := customerResponse{ID: c.ID, Status: statusOrDefault(kyc.Status)}
	if resp.Status == scenario.KYCNeedsInfo {
		resp.Fields = missingFields(kyc.MissingFields)
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// PutCustomer handles PUT /customer, accepting (and ignoring) submitted KYC
// fields and returning the customer id.
func (h *Handlers) PutCustomer(w http.ResponseWriter, r *http.Request) {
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
	memo := r.PostForm.Get("memo")
	c := h.store.UpsertCustomer(account, memo)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"id": c.ID})
}

func statusOrDefault(s string) string {
	if s == "" {
		return scenario.KYCAccepted
	}
	return s
}

func missingFields(names []string) map[string]fieldSpec {
	if len(names) == 0 {
		names = []string{"first_name", "last_name", "email_address"}
	}
	out := make(map[string]fieldSpec, len(names))
	for _, n := range names {
		out[n] = fieldSpec{Type: "string", Description: "required by the active scenario"}
	}
	return out
}
