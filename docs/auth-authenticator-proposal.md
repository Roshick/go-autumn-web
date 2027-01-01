# Design proposal: Authenticator/Principal authentication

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

## Proposal

Make validation **produce** the authenticated identity, and let the
authorization middleware place it into the context in the same step. The
`auth` package stays a single package; the principal keeps a typed JWT
field.

```go
// Principal is the authenticated identity produced by an Authenticator.
type Principal struct {
    Subject string    // username (basic auth) or the token "sub" claim (bearer auth)
    JWT     jwt.Token // the verified token for bearer auth; nil for other methods
}

// Authenticator validates a request and returns the Principal it
// authenticates, or an error explaining why it rejected the request.
type Authenticator func(req *http.Request) (*Principal, error)
```

The existing constructors keep their names but return the new type:

```go
func AllowBasicAuthUser(options AllowBasicAuthUserOptions) Authenticator
// keeps sha256 + subtle.ConstantTimeCompare, keeps rejecting empty
// credentials; on success returns &Principal{Subject: username}

func AllowBearerTokenUser(opts AllowBearerTokenUserOptions) Authenticator
// jwt.ParseRequest with the caller's ParseOptions; on success returns
// &Principal{Subject: token.Subject(), JWT: token}

func RejectAll() Authenticator
```

The middleware options rename one field:

```go
type AuthorizationMiddlewareOptions struct {
    Authenticators []Authenticator // was: AuthorizationFns []AuthorizationFn
    ErrorResponse  render.Renderer
}
```

The middleware iterates the authenticators, stores the first successful
principal in the context, and calls the next handler:

```go
principal, err := authenticator(req)
if err != nil || principal == nil {
    reasons = append(reasons, ...) // (nil, nil) is treated as a failure: fail closed
    continue
}
next.ServeHTTP(w, req.WithContext(ContextWithPrincipal(req.Context(), *principal)))
return
```

Context helpers replace the JWT-specific ones:

```go
func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context
func PrincipalFromContext(ctx context.Context) *Principal // nil when absent
```

Usage becomes a single middleware:

```go
r.Use(auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
    Authenticators: []auth.Authenticator{
        auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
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
// p.Subject, p.JWT
```

## Why this is better

- **One step, not two.** Validation produces the principal; the middleware
  injects it. No second middleware, no re-parsing an already verified token.
- **Fail-closed by construction.** The principal in the context is by
  definition the one an authenticator just accepted. There is no ordering
  hazard and no way to place unverified claims into the context. A broken
  authenticator returning `(nil, nil)` is treated as a rejection.
- **No side-effecting "auth functions".** An `Authenticator` is a pure
  `request -> (identity | error)` function, easy to unit test in isolation.
- **Rejection reasons become loggable.** The `error` result fixes the
  documented audit-log limitation: the middleware can join all reasons
  (`errors.Join`) and log them (would need a new `logging.LogFieldReason`).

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

## Considered and rejected (2027-01-01)

Two alternatives were evaluated and deliberately **not** chosen, so the
reasoning is not re-litigated later:

1. **Splitting jwx into an optional `auth/jwtauth` subpackage.** Motivated by
   dependency hygiene: the `auth` package imports jwx/jwkfetch, so even
   basic-auth-only users compile jwx into their binaries. Rejected because
   jwx is an intentional, established dependency of this library, no consumer
   has reported binary-size or compile-time problems, and the split would
   multiply import-path churn for a benefit nobody asked for. If a consumer
   ever does care, the split design is straightforward (opaque
   `Principal.Details any` payload + typed accessor helper in the subpackage)
   and can be done then.
2. **A generic `Principal[C any]` for the JWT field.** Rejected because it
   would not decouple anything: the jwx dependency comes from the package
   importing jwx, not from the struct field, so a generic principal would
   still drag jwx into every importer's build while adding type-parameter
   complexity.

### Dependency audit snapshot (reference)

Measured with `go list -deps` per package, for future reference:

| Package | Notable deps | Note |
|---|---|---|
| `auth` | jwx, jwkfetch (+ blackmagic, dsig, httprc) | Accepted as-is (see above) |
| `tracing` | otel/trace, go-autumn-slog | Only `NewTracingLoggerMiddleware` needs OTel; a `tracing/requestid` subpackage (request-ID middlewares are OTel-free) remains a possible future candidate if binary size ever matters |
| `metrics` | opentelemetry | Correct — an OTel metrics package should depend on OTel |
| `resiliency` | gobreaker, chi, render | gobreaker is tiny; no split needed |
| `logging`, `errors`, `validation` | chi/render, logging libs | Light and load-bearing |
| `security`, `contextutils`, `header` | none | Dependency-free |
| `testutils` | testify | Test-only by nature |

## Removed API (breaking)

- `AuthorizationFn` (replaced by `Authenticator`)
- `AuthorizationMiddlewareOptions.AuthorizationFns` (renamed `Authenticators`)
- `ContextJWTMiddleware`, `ContextWithJWT`, `JWTFromContext`
  (replaced by `ContextWithPrincipal` / `PrincipalFromContext`)

Per `AGENTS.md` this must **not** use breaking markers (`!` or breaking
footers): keep it in the v1.x line so go-semantic-release ships it as a
minor, and document `Breaking for consumers: ...` in the commit body and PR
description.

## Consumer impact

Checked 2027-01-01: the only known consumer, `manifest-maestro`, uses
`auth.NewBasicAuthTransport` (client-side), which is unaffected. No consumer
migration is required outside this repository.

## Implementation checklist (when picking this up)

- [ ] Rewrite `auth/middleware.go` (Authenticator, Principal, middleware,
      audit log with joined reasons) and `auth/context.go`
- [ ] Add `logging.LogFieldReason`
- [ ] Rewrite `auth/middleware_test.go` and `auth/auth_audit_test.go` for the
      new API (reuse the capturing fake-logger scaffolding)
- [ ] Tests: forged/expired/no-header tokens rejected, empty
      `ParseOptions` fails closed (jwx refuses without a verification key),
      principal reaches the handler context, `(nil, nil)` treated as failure,
      basic+bearer composition
- [ ] README auth section rewrite (drop the `ContextJWTMiddleware` warning
      section, document custom authenticators)
- [ ] Validate: `mise run fmt`, `mise run lint`,
      `GOEXPERIMENT=jsonv2 go test -race -count=1 ./...`