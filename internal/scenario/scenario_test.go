package scenario

import "testing"

func validScenario(name string) Scenario {
	return Scenario{
		Name:     name,
		KYC:      KYC{Status: KYCAccepted},
		Deposit:  Flow{Statuses: []string{"incomplete", "completed"}},
		Withdraw: Flow{Statuses: []string{"incomplete", "completed"}},
	}
}

func TestManagerActivate(t *testing.T) {
	t.Parallel()
	m, err := NewManager([]Scenario{validScenario("a"), validScenario("b")}, "a")
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if got := m.Active().Name; got != "a" {
		t.Fatalf("active = %q, want a", got)
	}
	if err := m.Activate("b"); err != nil {
		t.Fatalf("Activate(b): %v", err)
	}
	if got := m.Active().Name; got != "b" {
		t.Fatalf("active = %q, want b", got)
	}
	if err := m.Activate("missing"); err == nil {
		t.Fatal("Activate(missing) should fail")
	}
}

func TestManagerRejectsInvalid(t *testing.T) {
	t.Parallel()
	bad := validScenario("bad")
	bad.Deposit.Statuses = nil
	if _, err := NewManager([]Scenario{bad}, ""); err == nil {
		t.Fatal("expected error for scenario with no deposit statuses")
	}
}

func TestManagerRejectsDuplicateAndUnknownActive(t *testing.T) {
	t.Parallel()
	if _, err := NewManager([]Scenario{validScenario("x"), validScenario("x")}, ""); err == nil {
		t.Fatal("expected duplicate-name error")
	}
	if _, err := NewManager([]Scenario{validScenario("x")}, "nope"); err == nil {
		t.Fatal("expected unknown-active error")
	}
}

func TestKYCStatusDefault(t *testing.T) {
	t.Parallel()
	s := Scenario{}
	if got := s.KYCStatus(); got != KYCAccepted {
		t.Fatalf("default KYCStatus = %q, want %q", got, KYCAccepted)
	}
}

func TestValidateHTTPErrorRateRange(t *testing.T) {
	t.Parallel()
	s := validScenario("r")
	s.Fault.HTTPErrorRate = 1.5
	if err := s.Validate(); err == nil {
		t.Fatal("expected out-of-range http_error_rate error")
	}
}
