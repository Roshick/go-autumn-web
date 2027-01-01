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
authorization middleware place it into the context in the same step:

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
principal := auth.PrincipalFromContext(req.Context())
// principal.Subject, principal.JWT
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
- [ ] Tests for: forged/expired/no-header tokens rejected, empty
      `ParseOptions` fails closed (jwx refuses without a verification key),
      principal reaches the handler context, `(nil, nil)` treated as failure,
      basic+bearer composition
- [ ] README auth section rewrite (drop the `ContextJWTMiddleware` warning
      section)
- [ ] Validate: `mise run fmt`, `mise run lint`,
      `GOEXPERIMENT=jsonv2 go test -race -count=1 ./...`