# AnchorMock

A disposable, scriptable **mock Stellar anchor** for testing wallets and
clients. Point your app at AnchorMock's `stellar.toml` and exercise every
SEP-10 / SEP-12 / SEP-24 flow — including the failure paths — locally, in CI,
without running a full anchor stack or sharing a live testnet anchor.

The official tooling answers "does *my anchor* conform?" (Polaris, the Java/PHP
SDKs, the Anchor Platform, `@stellar/anchor-tests`). AnchorMock answers the
inverse: **"does my *wallet* behave when the anchor misbehaves?"** — KYC stuck
pending, a deposit that expires, a withdrawal that errors, an anchor that's slow
and flaky, a SEP-10 token refused. You pick the behaviour; the mock plays it.

## Why

Wallet and client teams need to test unhappy paths, and those are exactly the
states a real anchor won't produce on demand. AnchorMock makes each one a
one-line scenario switch, so the states are deterministic and reproducible in a
test suite.

## Quick start

```sh
go install github.com/anchormock/server/cmd/anchormock@latest
anchormock
# anchormock listening on :8080
# stellar.toml: http://localhost:8080/.well-known/stellar.toml
```

Or from a clone: `go run ./cmd/anchormock`.

Point your wallet at the home domain `localhost:8080` and run a deposit. The
transaction walks `incomplete → pending_user_transfer_start → pending_anchor →
completed`, advancing every few seconds.

Switch to a failure scenario at any time — no restart:

```sh
curl -X PUT localhost:8080/control/scenario -d '{"name":"kyc_rejected"}'
```

Supply your own scenarios with a YAML file (replaces the built-ins):

```sh
go run ./cmd/anchormock --scenarios examples/scenarios.yaml
```

## Built-in scenarios

| Name | What it does |
|------|--------------|
| `happy_path` | KYC accepted; deposit and withdrawal complete cleanly. |
| `kyc_pending` | KYC never clears; transfers wait on the anchor. |
| `kyc_needs_info` | SEP-12 asks for more fields before proceeding. |
| `kyc_rejected` | KYC rejected; transfers error. |
| `deposit_expired` | User never completes the off-chain transfer; it expires. |
| `refunded` | Transfer completes, then is fully refunded. |
| `flaky` | Happy path behind added latency and intermittent 503s. |
| `auth_rejected` | SEP-10 challenge verifies but the anchor refuses a token. |

## SEP coverage

- **SEP-1** — serves `stellar.toml` advertising the signing key and endpoints.
- **SEP-10** — genuine challenge/response web auth. The challenge is built and
  verified with the Stellar SDK, so your real signing and verification code is
  exercised, and a JWT is issued on success.
- **SEP-12** — KYC customer status, driven by the active scenario.
- **SEP-24** — hosted (interactive) deposit and withdrawal, with a transaction
  that walks the scenario's status flow.

SEP-6 and SEP-31 are on the roadmap.

## Control API

Out-of-band endpoints (never faulted) for tests and tooling to steer the mock:

| Method & path | Purpose |
|---------------|---------|
| `GET /control/scenarios` | List scenarios and the active one. |
| `GET /control/scenario` | The active scenario in full. |
| `PUT /control/scenario` | Switch scenario: body `{"name":"..."}`. |
| `GET /control/transactions` | List every in-flight transaction (no token). |
| `POST /control/transactions/{id}/advance` | Nudge a transaction one step. |
| `GET /health` | Liveness check. |

Nudging is what makes flows deterministic in CI: leave `auto_advance_seconds` at
zero and drive each transition from your test instead of waiting on a timer.

## Configuration

All optional; sensible testnet defaults are used.

| Env var | Default | Meaning |
|---------|---------|---------|
| `ANCHORMOCK_ADDR` | `:8080` | Listen address. |
| `ANCHORMOCK_BASE_URL` | `http://localhost:8080` | Public base URL used in links. |
| `ANCHORMOCK_NETWORK` | Test SDF Network | Network passphrase. |
| `ANCHORMOCK_SIGNING_SEED` | random | SEP-10 server signing seed (`S...`). |
| `ANCHORMOCK_JWT_SECRET` | random | HMAC secret for issued JWTs. |
| `ANCHORMOCK_HOME_DOMAIN` | `localhost:8080` | SEP-10 home domain. |
| `ANCHORMOCK_ASSET_CODE` | `USDC` | Advertised asset code. |
| `ANCHORMOCK_SCENARIO` | `happy_path` | Scenario active at startup. |

## Part of AnchorMock

This is the core server. The project also includes:

- **[dashboard](https://github.com/anchormock/dashboard)** — a web UI to flip
  scenarios live and watch transactions.
  **[Live demo →](https://anchormock.github.io/dashboard/)**
- **[examples](https://github.com/anchormock/examples)** — a runnable
  TypeScript wallet harness driving real SEP-10/24 flows against this server.

## Status

Working and released (`v0.1.0`): SEP-1/10/12/24 are implemented and tested end
to end, including a real SEP-10 sign-and-verify handshake, with public CI on
every push. SEP-6 and SEP-31 are on the roadmap.

## License

Apache-2.0. See [LICENSE](LICENSE).
