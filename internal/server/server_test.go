package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stellar/go/keypair"
	"github.com/stellar/go/txnbuild"

	"github.com/anchormock/server/internal/config"
	"github.com/anchormock/server/internal/server"
)

func newTestServer(t *testing.T) (*httptest.Server, config.Config) {
	t.Helper()
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	return ts, cfg
}

// authenticate runs the full SEP-10 handshake and returns the issued JWT.
func authenticate(t *testing.T, ts *httptest.Server, network string, kp *keypair.Full) (string, int) {
	t.Helper()

	resp, err := http.Get(ts.URL + "/auth?account=" + kp.Address())
	if err != nil {
		t.Fatalf("GET /auth: %v", err)
	}
	var challenge struct {
		Transaction       string `json:"transaction"`
		NetworkPassphrase string `json:"network_passphrase"`
	}
	decode(t, resp, &challenge)
	if challenge.Transaction == "" {
		t.Fatal("empty challenge transaction")
	}

	gtx, err := txnbuild.TransactionFromXDR(challenge.Transaction)
	if err != nil {
		t.Fatalf("TransactionFromXDR: %v", err)
	}
	tx, ok := gtx.Transaction()
	if !ok {
		t.Fatal("challenge is not a simple transaction")
	}
	signed, err := tx.Sign(network, kp)
	if err != nil {
		t.Fatalf("signing challenge: %v", err)
	}
	signedB64, err := signed.Base64()
	if err != nil {
		t.Fatalf("encoding signed challenge: %v", err)
	}

	body, _ := json.Marshal(map[string]string{"transaction": signedB64})
	tokResp, err := http.Post(ts.URL+"/auth", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("POST /auth: %v", err)
	}
	if tokResp.StatusCode != http.StatusOK {
		return "", tokResp.StatusCode
	}
	var tok struct {
		Token string `json:"token"`
	}
	decode(t, tokResp, &tok)
	return tok.Token, http.StatusOK
}

func TestStellarTOMLServed(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)
	resp, err := http.Get(ts.URL + "/.well-known/stellar.toml")
	if err != nil {
		t.Fatalf("GET stellar.toml: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	toml := string(b)
	for _, want := range []string{"SIGNING_KEY", "WEB_AUTH_ENDPOINT", "TRANSFER_SERVER_SEP0024", "[[CURRENCIES]]"} {
		if !strings.Contains(toml, want) {
			t.Errorf("stellar.toml missing %q\n%s", want, toml)
		}
	}
}

func TestSEP10AndDepositFlow(t *testing.T) {
	t.Parallel()
	ts, cfg := newTestServer(t)
	kp, err := keypair.Random()
	if err != nil {
		t.Fatalf("keypair: %v", err)
	}

	token, status := authenticate(t, ts, cfg.Network, kp)
	if status != http.StatusOK || token == "" {
		t.Fatalf("authentication failed: status=%d token=%q", status, token)
	}

	// Start an interactive deposit.
	form := url.Values{"account": {kp.Address()}, "amount": {"100"}}
	id := postForm(t, ts, token, "/sep24/transactions/deposit/interactive", form)["id"].(string)
	if id == "" {
		t.Fatal("deposit returned no transaction id")
	}

	// Initial status.
	if got := getTxnStatus(t, ts, token, id); got != "incomplete" {
		t.Fatalf("initial status = %q, want incomplete", got)
	}

	// Nudge to terminal: happy_path deposit has 4 statuses, so 3 advances.
	var terminal bool
	for i := 0; i < 3; i++ {
		terminal = advance(t, ts, id)
	}
	if !terminal {
		t.Fatal("transaction not terminal after 3 advances")
	}
	if got := getTxnStatus(t, ts, token, id); got != "completed" {
		t.Fatalf("final status = %q, want completed", got)
	}
}

func TestKYCNeedsInfoScenario(t *testing.T) {
	t.Parallel()
	ts, cfg := newTestServer(t)
	kp, _ := keypair.Random()
	token, _ := authenticate(t, ts, cfg.Network, kp)

	setScenario(t, ts, "kyc_needs_info")

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/sep12/customer?account="+kp.Address(), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET customer: %v", err)
	}
	var c struct {
		Status string         `json:"status"`
		Fields map[string]any `json:"fields"`
	}
	decode(t, resp, &c)
	if c.Status != "NEEDS_INFO" {
		t.Fatalf("kyc status = %q, want NEEDS_INFO", c.Status)
	}
	if len(c.Fields) == 0 {
		t.Fatal("NEEDS_INFO response should list missing fields")
	}
}

func TestAuthRejectedScenario(t *testing.T) {
	t.Parallel()
	ts, cfg := newTestServer(t)
	setScenario(t, ts, "auth_rejected")

	kp, _ := keypair.Random()
	_, status := authenticate(t, ts, cfg.Network, kp)
	if status != http.StatusForbidden {
		t.Fatalf("auth_rejected: POST /auth status = %d, want 403", status)
	}
}

func TestProtectedEndpointRequiresToken(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)
	resp, err := http.Get(ts.URL + "/sep24/transactions")
	if err != nil {
		t.Fatalf("GET transactions: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestCORSPreflight(t *testing.T) {
	t.Parallel()
	ts, _ := newTestServer(t)
	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/sep24/info", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("OPTIONS preflight: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", resp.StatusCode)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("Allow-Origin = %q, want *", got)
	}
}

// --- helpers ---

func decode(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
}

func postForm(t *testing.T, ts *httptest.Server, token, path string, form url.Values) map[string]any {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s status = %d", path, resp.StatusCode)
	}
	out := map[string]any{}
	decode(t, resp, &out)
	return out
}

func getTxnStatus(t *testing.T, ts *httptest.Server, token, id string) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/sep24/transaction?id="+id, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET transaction: %v", err)
	}
	var out struct {
		Transaction map[string]any `json:"transaction"`
	}
	decode(t, resp, &out)
	s, _ := out.Transaction["status"].(string)
	return s
}

func advance(t *testing.T, ts *httptest.Server, id string) bool {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/control/transactions/"+id+"/advance", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	var out struct {
		Terminal bool `json:"terminal"`
	}
	decode(t, resp, &out)
	return out.Terminal
}

func setScenario(t *testing.T, ts *httptest.Server, name string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name})
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/control/scenario", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("set scenario: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set scenario %q status = %d", name, resp.StatusCode)
	}
}
