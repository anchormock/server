package store

import (
	"testing"
	"time"
)

func TestAdvanceWalksFlowAndRestsAtTerminal(t *testing.T) {
	t.Parallel()
	s := New()
	tx := s.CreateTransaction(NewTransaction{
		Kind:     Deposit,
		Statuses: []string{"incomplete", "pending_anchor", "completed"},
	})
	if got := tx.Status(); got != "incomplete" {
		t.Fatalf("initial status = %q, want incomplete", got)
	}
	s.Advance(tx.ID)
	if got, _ := s.Transaction(tx.ID); got.Status() != "pending_anchor" {
		t.Fatalf("after 1 advance = %q, want pending_anchor", got.Status())
	}
	s.Advance(tx.ID)
	got, _ := s.Transaction(tx.ID)
	if got.Status() != "completed" || !got.Terminal() {
		t.Fatalf("after 2 advances = %q terminal=%v, want completed/true", got.Status(), got.Terminal())
	}
	// Advancing past the end is a no-op.
	s.Advance(tx.ID)
	if got, _ := s.Transaction(tx.ID); got.Status() != "completed" {
		t.Fatalf("advance past terminal changed status to %q", got.Status())
	}
}

func TestAutoAdvanceByClock(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := New()
	s.SetClock(func() time.Time { return now })
	tx := s.CreateTransaction(NewTransaction{
		Kind:               Deposit,
		Statuses:           []string{"incomplete", "pending_anchor", "completed"},
		AutoAdvanceSeconds: 10,
	})
	// No time elapsed: still at the start.
	if got, _ := s.Transaction(tx.ID); got.Status() != "incomplete" {
		t.Fatalf("status at t0 = %q, want incomplete", got.Status())
	}
	// 25s later: two 10s intervals have passed -> two steps -> completed.
	now = now.Add(25 * time.Second)
	got, _ := s.Transaction(tx.ID)
	if got.Status() != "completed" {
		t.Fatalf("status at t+25s = %q, want completed", got.Status())
	}
}

func TestUpsertCustomerIsStable(t *testing.T) {
	t.Parallel()
	s := New()
	a := s.UpsertCustomer("GABC", "")
	b := s.UpsertCustomer("GABC", "")
	if a.ID != b.ID {
		t.Fatalf("UpsertCustomer returned different ids %q and %q for the same account", a.ID, b.ID)
	}
	c := s.UpsertCustomer("GABC", "17")
	if c.ID == a.ID {
		t.Fatal("different memo should yield a different customer")
	}
}

func TestTransactionsFilterByAccount(t *testing.T) {
	t.Parallel()
	s := New()
	s.CreateTransaction(NewTransaction{Kind: Deposit, Account: "GAAA", Statuses: []string{"incomplete"}})
	s.CreateTransaction(NewTransaction{Kind: Deposit, Account: "GBBB", Statuses: []string{"incomplete"}})
	if got := s.Transactions("GAAA"); len(got) != 1 {
		t.Fatalf("filtered list len = %d, want 1", len(got))
	}
	if got := s.Transactions(""); len(got) != 2 {
		t.Fatalf("unfiltered list len = %d, want 2", len(got))
	}
}
