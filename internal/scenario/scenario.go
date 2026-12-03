// Package scenario models how the mock anchor behaves for a given test run.
//
// A Scenario is a declarative description of the anchor's responses: how KYC
// resolves, the sequence of statuses a deposit or withdrawal walks through, and
// any faults (latency, HTTP errors, auth rejection) to inject. Swapping the
// active scenario reshapes every endpoint's behaviour at once, which is what
// lets a wallet or client exercise its unhappy paths deterministically.
package scenario

import (
	"fmt"
	"sync"
)

// KYC resolution outcomes, mapped onto SEP-12 customer statuses.
const (
	KYCAccepted   = "ACCEPTED"
	KYCProcessing = "PROCESSING"
	KYCNeedsInfo  = "NEEDS_INFO"
	KYCRejected   = "REJECTED"
)

// KYC holds the SEP-12 outcome. When Status is KYCNeedsInfo the listed fields
// are reported back as missing so the client can test its "collect more KYC"
// path.
type KYC struct {
	Status        string   `json:"status" yaml:"status"`
	MissingFields []string `json:"missing_fields,omitempty" yaml:"missing_fields,omitempty"`
}

// Flow describes the lifecycle of a SEP-24 or SEP-31 transaction as an ordered
// list of statuses. A transaction created under this flow starts at Statuses[0]
// and advances one step each time it is nudged, resting on the final status
// (which is normally a terminal one such as "completed", "refunded" or "error").
type Flow struct {
	Statuses []string `json:"statuses" yaml:"statuses"`
	// AutoAdvanceSeconds, when > 0, advances a transaction one step whenever
	// that many seconds have elapsed since its last advance, so time alone
	// drives the flow. When 0, the flow only advances on an explicit nudge
	// via the control API, which is what CI runs want for determinism.
	AutoAdvanceSeconds int `json:"auto_advance_seconds" yaml:"auto_advance_seconds"`
}

// Fault injects transport-level failures independent of the business flow.
type Fault struct {
	// LatencyMs is added to every response.
	LatencyMs int `json:"latency_ms" yaml:"latency_ms"`
	// HTTPErrorRate is the probability [0,1] that a request short-circuits
	// with HTTPErrorStatus instead of its normal response.
	HTTPErrorRate float64 `json:"http_error_rate" yaml:"http_error_rate"`
	// HTTPErrorStatus is the status code returned when an injected error
	// fires; defaults to 503 when left at 0.
	HTTPErrorStatus int `json:"http_error_status" yaml:"http_error_status"`
	// RejectAuth makes SEP-10 refuse to issue a token, simulating an anchor
	// that rejects a client even after a valid challenge signature.
	RejectAuth bool `json:"reject_auth" yaml:"reject_auth"`
}

// Scenario is a complete, named behaviour profile.
type Scenario struct {
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description" yaml:"description"`
	KYC         KYC    `json:"kyc" yaml:"kyc"`
	Deposit     Flow   `json:"deposit" yaml:"deposit"`
	Withdraw    Flow   `json:"withdraw" yaml:"withdraw"`
	Fault       Fault  `json:"fault" yaml:"fault"`
}

// Validate reports whether the scenario is internally consistent.
func (s Scenario) Validate() error {
	if s.Name == "" {
		return fmt.Errorf("scenario has no name")
	}
	switch s.KYC.Status {
	case KYCAccepted, KYCProcessing, KYCNeedsInfo, KYCRejected:
	case "":
		// treated as ACCEPTED at read time
	default:
		return fmt.Errorf("scenario %q: unknown kyc status %q", s.Name, s.KYC.Status)
	}
	if len(s.Deposit.Statuses) == 0 {
		return fmt.Errorf("scenario %q: deposit flow has no statuses", s.Name)
	}
	if len(s.Withdraw.Statuses) == 0 {
		return fmt.Errorf("scenario %q: withdraw flow has no statuses", s.Name)
	}
	if s.Fault.HTTPErrorRate < 0 || s.Fault.HTTPErrorRate > 1 {
		return fmt.Errorf("scenario %q: http_error_rate %v out of range [0,1]", s.Name, s.Fault.HTTPErrorRate)
	}
	return nil
}

// KYCStatus returns the configured KYC status, defaulting to ACCEPTED.
func (s Scenario) KYCStatus() string {
	if s.KYC.Status == "" {
		return KYCAccepted
	}
	return s.KYC.Status
}

// Manager holds the registered scenarios and tracks which one is active. It is
// safe for concurrent use: the control API may switch scenarios while requests
// are being served.
type Manager struct {
	mu        sync.RWMutex
	scenarios map[string]Scenario
	active    string
}

// NewManager builds a Manager from a set of scenarios, making the first of
// defaultName/the sole scenario active. It returns an error if any scenario is
// invalid or if active names an unknown scenario.
func NewManager(scenarios []Scenario, active string) (*Manager, error) {
	if len(scenarios) == 0 {
		return nil, fmt.Errorf("no scenarios provided")
	}
	m := &Manager{scenarios: make(map[string]Scenario, len(scenarios))}
	for _, s := range scenarios {
		if err := s.Validate(); err != nil {
			return nil, err
		}
		if _, dup := m.scenarios[s.Name]; dup {
			return nil, fmt.Errorf("duplicate scenario name %q", s.Name)
		}
		m.scenarios[s.Name] = s
	}
	if active == "" {
		active = scenarios[0].Name
	}
	if _, ok := m.scenarios[active]; !ok {
		return nil, fmt.Errorf("active scenario %q not found", active)
	}
	m.active = active
	return m, nil
}

// Active returns the currently active scenario.
func (m *Manager) Active() Scenario {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.scenarios[m.active]
}

// Activate switches the active scenario, returning an error if the name is
// unknown.
func (m *Manager) Activate(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.scenarios[name]; !ok {
		return fmt.Errorf("unknown scenario %q", name)
	}
	m.active = name
	return nil
}

// Names returns the registered scenario names in no particular order.
func (m *Manager) Names() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make([]string, 0, len(m.scenarios))
	for n := range m.scenarios {
		names = append(names, n)
	}
	return names
}

// Get returns a scenario by name.
func (m *Manager) Get(name string) (Scenario, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.scenarios[name]
	return s, ok
}
