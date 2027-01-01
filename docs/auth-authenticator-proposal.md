# Design proposal: Authenticator/Principal authentication with a JWT-free core

**Status:** proposal, not implemented. Kept here for later evaluation.

## Problem

Today, getting an authenticated identity into the request context requires
**two** middlewares:

```go
// 1. validate the request (bool predicate, no identity produced)
r.Use(auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
    AuthorizationFns: []auth.AuthorizationFn{
        auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
            ParseOptions: []jwt.ParseOption{jwt.WithKey(jwa.HS256(), key)},
        }),
    },
}))
// 2. re-parse the bearer token and put it into the context
r.Use(auth.NewContextJWTMiddleware(nil))
// handlers then call auth.JWTFromContext(req.Context())
```

The awkwardness:

- `AuthorizationFn` is a pure `func(*http.Request) bool` predicate. It
  validates but throws away the identity it just verified, so the second
  middleware has to parse the token **again**.
- The two-middleware composition is easy to get wrong: `ContextJWTMiddleware`
  intentionally does not verify (it parses with `jwt.WithVerify(false)`), so
  using it without a verifying authorization function in front of it puts
  unverified, forgeable claims into the context. The safety of the pattern
  depends entirely on middleware ordering, which nothing enforces.
- The `bool` result cannot carry a rejection reason, which is a documented
  limitation of the audit log ("the entry carries no failure reason").

There is a second, structural problem: the `auth` package **imports jwx and
jwkfetch directly** (for `AllowBearerTokenUser` and
`NewRemoteKeySetProvider`). Anyone who imports `auth` — even only for
`AllowBasicAuthUser` — compiles the whole jwx package graph
(`jwx`, `jwkfetch`, `blackmagic`, `dsig`, `httprc`, ...) into their binary,
whether they use JWTs or not.

## Proposal: two packages — a JWT-free core and an optional `auth/jwtauth`

### Core `auth` package (zero jwx imports)

```go
// Principal is the authenticated identity produced by an Authenticator.
type Principal struct {
    Subject string // username, api-key owner, token "sub", ... — the scheme decides
    Details any    // opaque, scheme-specific payload (e.g. jwt.Token); nil if none
}

// Authenticator validates a request and returns the Principal it
// authenticates, or an error explaining why it rejected the request.
type Authenticator func(req *http.Request) (*Principal, error)
```

Shipped in the core:

```go
func AllowBasicAuthUser(options AllowBasicAuthUserOptions) Authenticator
// keeps sha256 + subtle.ConstantTimeCompare, keeps rejecting empty
// credentials; on success returns &Principal{Subject: username}

func RejectAll() Authenticator

type AuthorizationMiddlewareOptions struct {
    Authenticators []Authenticator // was: AuthorizationFns []AuthorizationFn
    ErrorResponse  render.Renderer
}

func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context
func PrincipalFromContext(ctx context.Context) *Principal // nil when absent
```

### Optional `auth/jwtauth` subpackage (imports jwx + jwkfetch)

```go
func BearerAuthenticator(opts BearerAuthenticatorOptions) auth.Authenticator
// jwt.ParseRequest with the caller's ParseOptions; on success returns
// &auth.Principal{Subject: token.Subject(), Details: token}

type RemoteKeySetProvider ... // moves here: it is jwkfetch-based anyway

func TokenFromPrincipal(p *auth.Principal) (jwt.Token, bool)
// typed escape hatch: ok := ...; asserts p.Details.(jwt.Token)
```

The core never mentions `jwt.Token`; the subpackage type-asserts it back out.
A consumer that does not use bearer auth imports only `auth` and never sees
jwx. A JWT consumer imports both.

### Usage

```go
import (
    "github.com/Roshick/go-autumn-web/auth"
    "github.com/Roshick/go-autumn-web/auth/jwtauth" // optional
)

r.Use(auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
    Authenticators: []auth.Authenticator{
        jwtauth.BearerAuthenticator(jwtauth.BearerAuthenticatorOptions{
            ParseOptions: []jwt.ParseOption{jwt.WithKey(jwa.HS256(), key)},
        }),
        auth.AllowBasicAuthUser(auth.AllowBasicAuthUserOptions{
            Username: "admin",
            Password: os.Getenv("ADMIN_PASSWORD"),
        }),
    },
}))

// in the handler:
p := auth.PrincipalFromContext(req.Context())
// p.Subject; for the verified JWT: jwtauth.TokenFromPrincipal(p)
```

### The middleware loop (core)

The middleware iterates the authenticators, stores the first successful
principal in the context, and calls the next handler:

```go
principal, err := authenticator(req)
if err != nil || principal == nil {
    reasons = append(reasons, ...) // (nil, nil) is treated as a failure: fail closed
    continue
}
next.ServeHTTP(w, req.WithContext(auth.ContextWithPrincipal(req.Context(), *principal)))
return
```

## Why this is better

- **One step, not two.** Validation produces the principal; the middleware
  injects it. No second middleware, no re-parsing an already verified token.
- **Fail-closed by construction.** The principal in the context is by
  definition the one an authenticator just accepted. There is no ordering
  hazard and no way to place unverified claims into the context. A broken
  authenticator returning `(nil, nil)` is treated as a rejection.
- **Rejection reasons become loggable.** The `error` result fixes the
  documented audit-log limitation: the middleware can join all reasons
  (`errors.Join`) and log them (would need a new `logging.LogFieldReason`).
- **Dependency hygiene.** jwx becomes opt-in at the package level instead of
  mandatory for every `auth` user.

## Genericity: the type stays open, custom schemes are first-class

`Authenticator` is a plain function type — any authentication scheme can be
plugged in; the shipped constructors are only conveniences:

```go
func AllowApiKeyUser(keys map[string]string) auth.Authenticator {
    return func(req *http.Request) (*auth.Principal, error) {
        key := req.Header.Get("X-API-Key")
        if subject, ok := keys[key]; ok {
            return &auth.Principal{Subject: subject}, nil
        }
        return nil, errors.New("unknown api key")
    }
}
```

API keys, HMAC signatures, mTLS client certs, session cookies — all work,
and custom schemes get *more* than before: they can return a meaningful
rejection error for the audit log, which the old `bool` never could.

### Why not generics for `Principal`?

A generic `Principal[C any]` (e.g. `Principal[jwt.Token]`) was considered and
rejected: it does not decouple anything. The jwx dependency comes from the
**package importing jwx**, not from a struct field — a generic principal in
the same package would still drag jwx into every importer's build, and
generic instantiations buy nothing at link time here. The only mechanism that
actually removes the dependency for non-JWT users is the package split above.
Generics would add type-parameter complexity on top without solving the
problem they were meant to solve.

### Trade-off of `Details any`

The price of the split is that the core cannot type the JWT field:
`Details any` loses the compile-time type of `jwt.Token`. The
`jwtauth.TokenFromPrincipal` helper restores a typed, checked access path for
the common case, and other schemes can stash whatever they need (e.g. a
`*tls.ConnectionState` for mTLS) without the core knowing.

## Dependency audit: other split candidates in this library

Measured 2027-01-01 with `go list -deps` per package (transitive module
deps, test files excluded):

| Package | Notable deps | Verdict |
|---|---|---|
| `auth` | **jwx, jwkfetch** (+ blackmagic, dsig, httprc) | **Split** — see above; by far the heaviest |
| `metrics` | opentelemetry (otel, metric, attribute) | Keep — an OTel metrics package *should* depend on OTel |
| `tracing` | otel/trace, go-autumn-slog | **Candidate** — the request-ID middlewares (`NewRequestIDHeaderMiddleware`, `NewRequestIDLoggerMiddleware`) need no OTel at all; a `tracing/requestid` subpackage would let non-OTel users skip otel/trace (+ its otel global, semconv, xxhash graph). Lower priority than auth: otel/trace is moderate, and consumers wanting distributed tracing usually have OTel anyway |
| `resiliency` | gobreaker, chi, render | Keep — gobreaker is tiny; splitting panic recovery / timeout / circuit breaker would fragment the API for little gain |
| `logging` | chi, go-autumn-logging, go-autumn-slog | Keep — all light and load-bearing |
| `errors`, `validation` | chi/render | Keep — minimal |
| `security`, `contextutils`, `header` | none | Already dependency-free |
| `testutils` | testify | Keep — test-only by nature; consumers use it from `_test.go` files |

Conclusion: `auth` is the only package where the dependency situation is
actually wrong today. `tracing/requestid` is a reasonable follow-up if binary
size ever matters to a consumer.

## Removed API (breaking)

- `AuthorizationFn` (replaced by `Authenticator`)
- `AuthorizationMiddlewareOptions.AuthorizationFns` (renamed `Authenticators`)
- `ContextJWTMiddleware`, `ContextWithJWT`, `JWTFromContext`
  (replaced by `ContextWithPrincipal` / `PrincipalFromContext`)
- `AllowBearerTokenUser`, `AllowBearerTokenUserOptions`,
  `NewRemoteKeySetProvider` (move to `auth/jwtauth` as
  `BearerAuthenticator` / `BearerAuthenticatorOptions` /
  `RemoteKeySetProvider`)

Per `AGENTS.md` this must **not** use breaking markers (`!` or breaking
footers): keep it in the v1.x line so go-semantic-release ships it as a
minor, and document `Breaking for consumers: ...` in the commit body and PR
description. Bundling the whole redesign (authenticator API + package split)
into this single breaking release is deliberate — it is the one moment where
the extra import-path churn costs nothing extra.

## Consumer impact

Checked 2027-01-01: the only known consumer, `manifest-maestro`, uses
`auth.NewBasicAuthTransport` (client-side), which is unaffected. No consumer
migration is required outside this repository.

## Implementation checklist (when picking this up)

- [ ] Rewrite `auth/middleware.go` (Authenticator, Principal, middleware,
      audit log with joined reasons) and `auth/context.go`; remove all jwx
      imports from the core package
- [ ] Create `auth/jwtauth` with `BearerAuthenticator`,
      `BearerAuthenticatorOptions`, `TokenFromPrincipal`, and the moved
      `RemoteKeySetProvider` (+ its tests)
- [ ] Add `logging.LogFieldReason`
- [ ] Rewrite `auth/middleware_test.go` and `auth/auth_audit_test.go` for the
      new API (reuse the capturing fake-logger scaffolding)
- [ ] Tests: forged/expired/no-header tokens rejected, empty
      `ParseOptions` fails closed (jwx refuses without a verification key),
      principal reaches the handler context, `(nil, nil)` treated as failure,
      basic+bearer composition, `TokenFromPrincipal` type assertion
- [ ] Verify the dependency goal: `go list -deps ./auth` contains no
      `lestrrat-go` / `jwx-go` modules; a test program importing only `auth`
      does not compile jwx
- [ ] README: auth section rewrite (drop the `ContextJWTMiddleware` warning
      section, document the split and custom authenticators)
- [ ] Validate: `mise run fmt`, `mise run lint`,
      `GOEXPERIMENT=jsonv2 go test -race -count=1 ./...`