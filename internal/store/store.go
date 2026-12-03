// Package store holds the in-memory state of the mock anchor: the SEP-24/31
// transactions in flight and the SEP-12 customers that have been registered.
//
// Everything lives in memory and is lost on restart, which is the right trade
// for a disposable test double. The store knows nothing about scenarios; the
// handlers decide a transaction's status flow when they create it and the store
// simply walks that flow.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Kind distinguishes a deposit from a withdrawal.
type Kind string

const (
	Deposit  Kind = "deposit"
	Withdraw Kind = "withdrawal"
)

// Transaction is a single SEP-24/31 transaction walking a status flow.
type Transaction struct {
	ID      string
	Kind    Kind
	Amount  string
	Asset   string
	Account string
	Memo    string

	// MoreInfoURL is the interactive URL handed back for SEP-24 flows.
	MoreInfoURL string
	// WithdrawAnchorAccount and WithdrawMemo tell a withdrawing wallet where
	// to send funds; populated for withdrawals only.
	WithdrawAnchorAccount string
	WithdrawMemo          string

	StartedAt time.Time

	statuses           []string
	idx                int
	autoAdvanceSeconds int
	lastAdvance        time.Time
}

// Status returns the transaction's current status.
func (t *Transaction) Status() string {
	if len(t.statuses) == 0 {
		return "incomplete"
	}
	return t.statuses[t.idx]
}

// Terminal reports whether the transaction has reached the end of its flow.
func (t *Transaction) Terminal() bool {
	return t.idx >= len(t.statuses)-1
}

// advance moves the transaction one step along its flow, if it can.
func (t *Transaction) advance(now time.Time) {
	if !t.Terminal() {
		t.idx++
		t.lastAdvance = now
	}
}

// maybeAutoAdvance advances the transaction if its flow is time-driven and
// enough time has elapsed. Multiple steps can fire if several intervals passed.
func (t *Transaction) maybeAutoAdvance(now time.Time) {
	if t.autoAdvanceSeconds <= 0 {
		return
	}
	step := time.Duration(t.autoAdvanceSeconds) * time.Second
	for !t.Terminal() && now.Sub(t.lastAdvance) >= step {
		t.idx++
		t.lastAdvance = t.lastAdvance.Add(step)
	}
}

// NewTransaction describes a transaction to create.
type NewTransaction struct {
	Kind                  Kind
	Amount                string
	Asset                 string
	Account               string
	Memo                  string
	MoreInfoURL           string
	WithdrawAnchorAccount string
	WithdrawMemo          string
	Statuses              []string
	AutoAdvanceSeconds    int
}

// Customer is a registered SEP-12 customer.
type Customer struct {
	ID        string
	Account   string
	Memo      string
	CreatedAt time.Time
}

// Store is the concurrency-safe in-memory state.
type Store struct {
	mu           sync.Mutex
	transactions map[string]*Transaction
	customers    map[string]*Customer // keyed by customer ID
	now          func() time.Time
}

// New returns an empty store.
func New() *Store {
	return &Store{
		transactions: make(map[string]*Transaction),
		customers:    make(map[string]*Customer),
		now:          time.Now,
	}
}

// SetClock overrides the time source; used by tests to drive auto-advance
// deterministically.
func (s *Store) SetClock(now func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// CreateTransaction stores a new transaction and returns it.
func (s *Store) CreateTransaction(nt NewTransaction) *Transaction {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	t := &Transaction{
		ID:                    newID(),
		Kind:                  nt.Kind,
		Amount:                nt.Amount,
		Asset:                 nt.Asset,
		Account:               nt.Account,
		Memo:                  nt.Memo,
		MoreInfoURL:           nt.MoreInfoURL,
		WithdrawAnchorAccount: nt.WithdrawAnchorAccount,
		WithdrawMemo:          nt.WithdrawMemo,
		StartedAt:             now,
		statuses:              append([]string(nil), nt.Statuses...),
		autoAdvanceSeconds:    nt.AutoAdvanceSeconds,
		lastAdvance:           now,
	}
	s.transactions[t.ID] = t
	return t
}

// Transaction returns a transaction by ID, applying any pending time-based
// advance first. The returned pointer is the live store entry.
func (s *Store) Transaction(id string) (*Transaction, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.transactions[id]
	if !ok {
		return nil, false
	}
	t.maybeAutoAdvance(s.now())
	return t, true
}

// Advance nudges a transaction one step along its flow and returns it.
func (s *Store) Advance(id string) (*Transaction, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.transactions[id]
	if !ok {
		return nil, false
	}
	t.advance(s.now())
	return t, true
}

// Transactions returns every stored transaction, applying pending time-based
// advances, filtered to the given account (empty account means all).
func (s *Store) Transactions(account string) []*Transaction {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	out := make([]*Transaction, 0, len(s.transactions))
	for _, t := range s.transactions {
		if account != "" && t.Account != account {
			continue
		}
		t.maybeAutoAdvance(now)
		out = append(out, t)
	}
	return out
}

// UpsertCustomer records a customer for an account/memo pair, returning the
// existing ID when one is already registered.
func (s *Store) UpsertCustomer(account, memo string) *Customer {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.customers {
		if c.Account == account && c.Memo == memo {
			return c
		}
	}
	c := &Customer{ID: newID(), Account: account, Memo: memo, CreatedAt: s.now()}
	s.customers[c.ID] = c
	return c
}

// Customer returns a customer by ID.
func (s *Store) Customer(id string) (*Customer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.customers[id]
	return c, ok
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// rand.Read never returns an error on the standard platforms; fall
		// back to a timestamp so an id is always produced.
		return hex.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano)))
	}
	return hex.EncodeToString(b)
}
