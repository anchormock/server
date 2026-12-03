// Package authctx carries the SEP-10 authenticated account through the request
// context, so the auth middleware and the protected handlers agree on where the
// caller's Stellar account lives.
package authctx

import "context"

type key struct{}

// WithAccount returns a copy of ctx carrying the authenticated account.
func WithAccount(ctx context.Context, account string) context.Context {
	return context.WithValue(ctx, key{}, account)
}

// Account returns the authenticated account from ctx, or "" if unauthenticated.
func Account(ctx context.Context) string {
	s, _ := ctx.Value(key{}).(string)
	return s
}
