// Package config assembles the mock anchor's runtime configuration from
// defaults, environment variables and an optional scenario file. It ships a set
// of built-in scenarios so the server is useful with zero configuration.
package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/anchormock/server/internal/scenario"
)

// Config is the fully resolved runtime configuration.
type Config struct {
	ListenAddr     string
	BaseURL        string
	Network        string
	SigningSeed    string
	JWTSecret      string
	HomeDomain     string
	WebAuthDomain  string
	AssetCode      string
	AssetIssuer    string
	WithdrawAnchor string
	Scenarios      []scenario.Scenario
	ActiveScenario string
}

// ScenarioFile is the YAML shape for supplying custom scenarios.
type ScenarioFile struct {
	Active    string              `yaml:"active"`
	Scenarios []scenario.Scenario `yaml:"scenarios"`
}

// Load builds a Config from defaults, overlaid by environment variables, and
// optionally replaces the scenario set from the file at scenarioPath.
func Load(scenarioPath string) (Config, error) {
	c := Config{
		ListenAddr:     envOr("ANCHORMOCK_ADDR", ":8080"),
		BaseURL:        envOr("ANCHORMOCK_BASE_URL", "http://localhost:8080"),
		Network:        envOr("ANCHORMOCK_NETWORK", "Test SDF Network ; September 2015"),
		SigningSeed:    os.Getenv("ANCHORMOCK_SIGNING_SEED"),
		JWTSecret:      os.Getenv("ANCHORMOCK_JWT_SECRET"),
		HomeDomain:     envOr("ANCHORMOCK_HOME_DOMAIN", "localhost:8080"),
		WebAuthDomain:  envOr("ANCHORMOCK_WEB_AUTH_DOMAIN", "localhost:8080"),
		AssetCode:      envOr("ANCHORMOCK_ASSET_CODE", "USDC"),
		AssetIssuer:    envOr("ANCHORMOCK_ASSET_ISSUER", "GA5ZSEJYB37JRC5AVCIA5MOP4RHTM335X2KGX3IHOJAPP5RE34K4KZVN"),
		WithdrawAnchor: envOr("ANCHORMOCK_WITHDRAW_ACCOUNT", "GCMOCKWITHDRAWANCHORACCOUNTAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
		Scenarios:      DefaultScenarios(),
		ActiveScenario: envOr("ANCHORMOCK_SCENARIO", "happy_path"),
	}

	if scenarioPath != "" {
		sf, err := loadScenarioFile(scenarioPath)
		if err != nil {
			return Config{}, err
		}
		if len(sf.Scenarios) > 0 {
			c.Scenarios = sf.Scenarios
		}
		if sf.Active != "" {
			c.ActiveScenario = sf.Active
		}
	}
	return c, nil
}

func loadScenarioFile(path string) (ScenarioFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return ScenarioFile{}, fmt.Errorf("reading scenario file: %w", err)
	}
	var sf ScenarioFile
	if err := yaml.Unmarshal(b, &sf); err != nil {
		return ScenarioFile{}, fmt.Errorf("parsing scenario file: %w", err)
	}
	return sf, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// DefaultScenarios returns the built-in scenario set covering the common happy
// and unhappy paths a wallet integration needs to exercise.
func DefaultScenarios() []scenario.Scenario {
	depositHappy := scenario.Flow{
		Statuses:           []string{"incomplete", "pending_user_transfer_start", "pending_anchor", "completed"},
		AutoAdvanceSeconds: 5,
	}
	withdrawHappy := scenario.Flow{
		Statuses:           []string{"incomplete", "pending_user_transfer_start", "pending_anchor", "completed"},
		AutoAdvanceSeconds: 5,
	}
	return []scenario.Scenario{
		{
			Name:        "happy_path",
			Description: "KYC accepted; deposit and withdrawal complete cleanly.",
			KYC:         scenario.KYC{Status: scenario.KYCAccepted},
			Deposit:     depositHappy,
			Withdraw:    withdrawHappy,
		},
		{
			Name:        "kyc_pending",
			Description: "KYC never clears; customer stays PROCESSING and transfers wait on the anchor.",
			KYC:         scenario.KYC{Status: scenario.KYCProcessing},
			Deposit:     scenario.Flow{Statuses: []string{"incomplete", "pending_anchor"}},
			Withdraw:    scenario.Flow{Statuses: []string{"incomplete", "pending_anchor"}},
		},
		{
			Name:        "kyc_needs_info",
			Description: "KYC requests more fields before it can proceed.",
			KYC:         scenario.KYC{Status: scenario.KYCNeedsInfo, MissingFields: []string{"first_name", "last_name", "email_address"}},
			Deposit:     scenario.Flow{Statuses: []string{"incomplete", "pending_anchor"}},
			Withdraw:    scenario.Flow{Statuses: []string{"incomplete", "pending_anchor"}},
		},
		{
			Name:        "kyc_rejected",
			Description: "KYC is rejected outright and transfers error.",
			KYC:         scenario.KYC{Status: scenario.KYCRejected},
			Deposit:     scenario.Flow{Statuses: []string{"incomplete", "error"}},
			Withdraw:    scenario.Flow{Statuses: []string{"incomplete", "error"}},
		},
		{
			Name:        "deposit_expired",
			Description: "The user never completes the off-chain transfer and the request expires.",
			KYC:         scenario.KYC{Status: scenario.KYCAccepted},
			Deposit:     scenario.Flow{Statuses: []string{"incomplete", "pending_user_transfer_start", "expired"}},
			Withdraw:    withdrawHappy,
		},
		{
			Name:        "refunded",
			Description: "The transfer completes then is fully refunded.",
			KYC:         scenario.KYC{Status: scenario.KYCAccepted},
			Deposit:     scenario.Flow{Statuses: []string{"incomplete", "pending_anchor", "completed", "refunded"}},
			Withdraw:    scenario.Flow{Statuses: []string{"incomplete", "pending_anchor", "completed", "refunded"}},
		},
		{
			Name:        "flaky",
			Description: "Happy path behind an unreliable transport: added latency and intermittent 503s.",
			KYC:         scenario.KYC{Status: scenario.KYCAccepted},
			Deposit:     depositHappy,
			Withdraw:    withdrawHappy,
			Fault:       scenario.Fault{LatencyMs: 400, HTTPErrorRate: 0.3, HTTPErrorStatus: 503},
		},
		{
			Name:        "auth_rejected",
			Description: "SEP-10 challenge verifies but the anchor refuses to issue a token.",
			KYC:         scenario.KYC{Status: scenario.KYCAccepted},
			Deposit:     depositHappy,
			Withdraw:    withdrawHappy,
			Fault:       scenario.Fault{RejectAuth: true},
		},
	}
}
