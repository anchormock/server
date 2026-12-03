// Package sep10 implements SEP-10 Stellar Web Authentication for the mock
// anchor: it hands out a signed challenge transaction and, once the client
// signs and returns it, issues a JWT the other SEPs accept.
//
// The challenge build/verify is delegated to the Stellar SDK so the mock
// produces genuinely valid SEP-10 challenges — a wallet's real signing and
// verification code is exercised, not a stub.
package sep10

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stellar/go/keypair"
	"github.com/stellar/go/txnbuild"

	"github.com/anchormock/server/internal/httpx"
)

// RejectFunc reports whether auth should be refused for the active scenario,
// letting the handler stay decoupled from the scenario package.
type RejectFunc func() bool

// Authenticator issues and verifies SEP-10 challenges and tokens.
type Authenticator struct {
	serverKP      *keypair.Full
	network       string
	webAuthDomain string
	homeDomains   []string
	jwtSecret     []byte
	jwtIssuer     string
	challengeTTL  time.Duration
	tokenTTL      time.Duration
	reject        RejectFunc
}

// Config configures an Authenticator.
type Config struct {
	ServerKP      *keypair.Full
	Network       string
	WebAuthDomain string
	HomeDomains   []string
	JWTSecret     []byte
	JWTIssuer     string
	ChallengeTTL  time.Duration
	TokenTTL      time.Duration
	Reject        RejectFunc
}

// New builds an Authenticator, applying sensible defaults for the TTLs.
func New(c Config) *Authenticator {
	if c.ChallengeTTL == 0 {
		c.ChallengeTTL = 5 * time.Minute
	}
	if c.TokenTTL == 0 {
		c.TokenTTL = 24 * time.Hour
	}
	if c.Reject == nil {
		c.Reject = func() bool { return false }
	}
	return &Authenticator{
		serverKP:      c.ServerKP,
		network:       c.Network,
		webAuthDomain: c.WebAuthDomain,
		homeDomains:   c.HomeDomains,
		jwtSecret:     c.JWTSecret,
		jwtIssuer:     c.JWTIssuer,
		challengeTTL:  c.ChallengeTTL,
		tokenTTL:      c.TokenTTL,
		reject:        c.Reject,
	}
}

// GetChallenge handles GET /auth, returning a signed challenge transaction.
func (a *Authenticator) GetChallenge(w http.ResponseWriter, r *http.Request) {
	account := r.URL.Query().Get("account")
	if account == "" {
		writeError(w, http.StatusBadRequest, "missing account parameter")
		return
	}
	homeDomain := r.URL.Query().Get("home_domain")
	if homeDomain == "" && len(a.homeDomains) > 0 {
		homeDomain = a.homeDomains[0]
	}

	tx, err := txnbuild.BuildChallengeTx(
		a.serverKP.Seed(),
		account,
		a.webAuthDomain,
		homeDomain,
		a.network,
		a.challengeTTL,
		nil,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("building challenge: %v", err))
		return
	}
	b64, err := tx.Base64()
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("encoding challenge: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"transaction":        b64,
		"network_passphrase": a.network,
	})
}

type tokenRequest struct {
	Transaction string `json:"transaction"`
}

// PostToken handles POST /auth: it verifies the signed challenge and issues a
// JWT. A scenario with RejectAuth set refuses even a validly signed challenge.
func (a *Authenticator) PostToken(w http.ResponseWriter, r *http.Request) {
	var req tokenRequest
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form body")
			return
		}
		req.Transaction = r.PostForm.Get("transaction")
	}
	if req.Transaction == "" {
		writeError(w, http.StatusBadRequest, "missing transaction")
		return
	}

	_, clientAccount, _, _, err := txnbuild.ReadChallengeTx(
		req.Transaction,
		a.serverKP.Address(),
		a.network,
		a.webAuthDomain,
		a.homeDomains,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid challenge: %v", err))
		return
	}

	if _, err := txnbuild.VerifyChallengeTxSigners(
		req.Transaction,
		a.serverKP.Address(),
		a.network,
		a.webAuthDomain,
		a.homeDomains,
		clientAccount,
	); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("challenge not signed by client: %v", err))
		return
	}

	if a.reject() {
		writeError(w, http.StatusForbidden, "authentication rejected by active scenario")
		return
	}

	token, err := a.issueToken(clientAccount)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("issuing token: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (a *Authenticator) issueToken(account string) (string, error) {
	now := time.Now()
	claims := jwt.RegisteredClaims{
		Issuer:    a.jwtIssuer,
		Subject:   account,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(a.tokenTTL)),
		ID:        fmt.Sprintf("%d", now.UnixNano()),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.jwtSecret)
}

// Verify parses and validates a JWT, returning the authenticated account.
func (a *Authenticator) Verify(tokenString string) (string, error) {
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method %v", t.Header["alg"])
		}
		return a.jwtSecret, nil
	})
	if err != nil {
		return "", err
	}
	if claims.Subject == "" {
		return "", fmt.Errorf("token has no subject")
	}
	return claims.Subject, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) { httpx.WriteJSON(w, status, v) }

func writeError(w http.ResponseWriter, status int, msg string) { httpx.WriteError(w, status, msg) }
