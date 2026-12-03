// Package server wires the SEP handlers, the scenario-driven fault middleware
// and the control API into a single http.Handler.
package server

import (
	"crypto/rand"
	"fmt"
	mrand "math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/stellar/go/keypair"

	"github.com/anchormock/server/internal/authctx"
	"github.com/anchormock/server/internal/config"
	"github.com/anchormock/server/internal/httpx"
	"github.com/anchormock/server/internal/scenario"
	"github.com/anchormock/server/internal/sep1"
	"github.com/anchormock/server/internal/sep10"
	"github.com/anchormock/server/internal/sep12"
	"github.com/anchormock/server/internal/sep24"
	"github.com/anchormock/server/internal/store"
)

// Server is the assembled mock anchor.
type Server struct {
	Handler   http.Handler
	Addr      string
	SigningKP *keypair.Full

	scenarios *scenario.Manager
	store     *store.Store
	auth      *sep10.Authenticator
}

// New assembles a Server from a resolved config.
func New(cfg config.Config) (*Server, error) {
	kp, err := resolveKeypair(cfg.SigningSeed)
	if err != nil {
		return nil, err
	}
	jwtSecret, err := resolveJWTSecret(cfg.JWTSecret)
	if err != nil {
		return nil, err
	}

	mgr, err := scenario.NewManager(cfg.Scenarios, cfg.ActiveScenario)
	if err != nil {
		return nil, err
	}
	st := store.New()

	auth := sep10.New(sep10.Config{
		ServerKP:      kp,
		Network:       cfg.Network,
		WebAuthDomain: cfg.WebAuthDomain,
		HomeDomains:   []string{cfg.HomeDomain},
		JWTSecret:     jwtSecret,
		JWTIssuer:     cfg.BaseURL,
		Reject:        func() bool { return mgr.Active().Fault.RejectAuth },
	})

	s := &Server{Addr: cfg.ListenAddr, SigningKP: kp, scenarios: mgr, store: st, auth: auth}

	sep1Handler := sep1.Handler(sep1.Config{
		Network:             cfg.Network,
		SigningKey:          kp.Address(),
		WebAuthEndpoint:     cfg.BaseURL + "/auth",
		TransferServerSEP24: cfg.BaseURL + "/sep24",
		KYCServer:           cfg.BaseURL + "/sep12",
		AssetCode:           cfg.AssetCode,
		AssetIssuer:         cfg.AssetIssuer,
	})

	sep24h := sep24.New(st, mgr.Active, sep24.Config{
		BaseURL:               cfg.BaseURL,
		AssetCode:             cfg.AssetCode,
		AssetIssuer:           cfg.AssetIssuer,
		WithdrawAnchorAccount: cfg.WithdrawAnchor,
	})
	sep12h := sep12.New(st, func() scenario.KYC { return mgr.Active().KYC })

	mux := http.NewServeMux()

	// SEP-1 and SEP-10 (public).
	mux.HandleFunc("GET /.well-known/stellar.toml", sep1Handler)
	mux.HandleFunc("GET /auth", s.fault(auth.GetChallenge))
	mux.HandleFunc("POST /auth", s.fault(auth.PostToken))

	// SEP-24.
	mux.HandleFunc("GET /sep24/info", s.fault(sep24h.Info))
	mux.HandleFunc("GET /sep24/interactive", sep24h.Interactive)
	mux.HandleFunc("POST /sep24/transactions/deposit/interactive", s.fault(s.authMW(sep24h.DepositInteractive)))
	mux.HandleFunc("POST /sep24/transactions/withdraw/interactive", s.fault(s.authMW(sep24h.WithdrawInteractive)))
	mux.HandleFunc("GET /sep24/transaction", s.fault(s.authMW(sep24h.Transaction)))
	mux.HandleFunc("GET /sep24/transactions", s.fault(s.authMW(sep24h.Transactions)))

	// SEP-12.
	mux.HandleFunc("GET /sep12/customer", s.fault(s.authMW(sep12h.GetCustomer)))
	mux.HandleFunc("PUT /sep12/customer", s.fault(s.authMW(sep12h.PutCustomer)))

	// Control API and health (never faulted).
	s.registerControl(mux)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	s.Handler = cors(mux)
	return s, nil
}

// cors makes the mock reachable from browser-based wallets and the dashboard,
// which run on a different origin. A mock anchor is only ever used for local
// and CI testing, so the policy is deliberately permissive, and preflight
// (OPTIONS) requests are answered directly.
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		h.Set("Access-Control-Max-Age", "86400")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// fault wraps a handler with the active scenario's latency and error injection.
func (s *Server) fault(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f := s.scenarios.Active().Fault
		if f.LatencyMs > 0 {
			time.Sleep(time.Duration(f.LatencyMs) * time.Millisecond)
		}
		if f.HTTPErrorRate > 0 && mrand.Float64() < f.HTTPErrorRate {
			status := f.HTTPErrorStatus
			if status == 0 {
				status = http.StatusServiceUnavailable
			}
			httpx.WriteError(w, status, "fault injected by active scenario")
			return
		}
		next(w, r)
	}
}

// authMW enforces a valid SEP-10 bearer token and stashes the account.
func (s *Server) authMW(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Bearer ") {
			httpx.WriteError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		account, err := s.auth.Verify(strings.TrimPrefix(h, "Bearer "))
		if err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, fmt.Sprintf("invalid token: %v", err))
			return
		}
		next(w, r.WithContext(authctx.WithAccount(r.Context(), account)))
	}
}

func resolveKeypair(seed string) (*keypair.Full, error) {
	if seed != "" {
		kp, err := keypair.ParseFull(seed)
		if err != nil {
			return nil, fmt.Errorf("parsing signing seed: %w", err)
		}
		return kp, nil
	}
	kp, err := keypair.Random()
	if err != nil {
		return nil, fmt.Errorf("generating signing key: %w", err)
	}
	return kp, nil
}

func resolveJWTSecret(secret string) ([]byte, error) {
	if secret != "" {
		return []byte(secret), nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("generating jwt secret: %w", err)
	}
	return b, nil
}
