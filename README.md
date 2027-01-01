# go-autumn-web

A comprehensive Go HTTP middleware library providing essential components for building robust web applications and services. This library offers a collection of middleware for authentication, logging, metrics, security, validation, and more.

[![Go Version](https://img.shields.io/badge/go-1.26.10%2B-blue.svg)](https://golang.org/dl/)
[![License](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)
[![Build](https://github.com/Roshick/go-autumn-web/actions/workflows/build.yaml/badge.svg)](https://github.com/Roshick/go-autumn-web/actions/workflows/build.yaml)

## Features

- 🔐 **Authentication & Authorization** - JWT and Basic Auth with pluggable authenticators
- 📊 **Metrics & Monitoring** - OpenTelemetry integration for request metrics
- 🔒 **Security** - CORS middleware with secure defaults, and input validation
- 📝 **Logging** - Structured logging with context propagation
- 🔄 **Resiliency** - Panic recovery and circuit breakers
- 🔍 **Tracing** - Distributed tracing with OpenTelemetry
- ✅ **Validation** - Request body and header validation
- 🧪 **Testing** - Test utilities and mock transports

## Installation

```bash
go get github.com/Roshick/go-autumn-web
```

## Quick Start

```go
package main

import (
    "net/http"
    "time"
    
    "github.com/go-chi/chi/v5"
    "github.com/Roshick/go-autumn-web/security"
    "github.com/Roshick/go-autumn-web/logging"
    "github.com/Roshick/go-autumn-web/metrics"
    "github.com/Roshick/go-autumn-web/resiliency"
	"github.com/Roshick/go-autumn-web/tracing"
)

func main() {
    r := chi.NewRouter()
    
    // Add middleware stack
	r.Use(resiliency.NewPanicRecoveryMiddleware(nil))
	r.Use(security.NewCORSMiddleware(nil))
	r.Use(tracing.NewRequestIDHeaderMiddleware(nil))
	r.Use(logging.NewContextLoggerMiddleware(nil))
	r.Use(tracing.NewRequestIDLoggerMiddleware(nil))
	r.Use(metrics.NewRequestMetricsMiddleware(nil))
	r.Use(logging.NewRequestLoggerMiddleware(nil))
    
    r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
        w.Write([]byte("OK"))
    })
    
    http.ListenAndServe(":8080", r)
}
```

## Middleware Components

### 🔐 Authentication (`auth`)

Provides JWT and Basic Authentication middleware built around pluggable
authenticators. An `auth.Authenticator` validates a request and returns the
`auth.Principal` it authenticates; `NewAuthorizationMiddleware` stores that
principal in the request context in the same step — there is no second
middleware to re-parse an accepted token.

```go
import "github.com/Roshick/go-autumn-web/auth"

// Basic Authentication
basicAuth := auth.AllowBasicAuthUser(auth.AllowBasicAuthUserOptions{
    Username: "admin",
    Password: "secret",
})

// JWT Authentication
jwtAuth := auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
    ParseOptions: []jwt.ParseOption{jwt.WithKey(jwa.HS256(), []byte("secret"))},
})

// JWT Authentication against a remote JWK Set (keys looked up by "kid")
jwksAuth := auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
    ParseOptions: []jwt.ParseOption{jwt.WithKeyProvider(
        auth.NewRemoteKeySetProvider("https://issuer.example/.well-known/jwks.json", nil),
    )},
})

// Authorization middleware: tries each authenticator in order; the first
// accepted principal is placed into the request context.
r.Use(auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
    Authenticators: []auth.Authenticator{jwtAuth, jwksAuth, basicAuth},
}))

// In your handler
func handleUser(w http.ResponseWriter, r *http.Request) {
    principal := auth.PrincipalFromContext(r.Context())
    if principal == nil {
        // no authorization middleware ran, or nothing accepted the request
        http.Error(w, "unauthorized", http.StatusUnauthorized)
        return
    }
    // principal.Subject is the username (basic auth) or the token "sub"
    // claim (bearer auth); principal.JWT holds the verified token.
}
```

The middleware fails closed: with no authenticators configured it defaults to
`auth.RejectAll()`, and a rejected request is answered with the configured
error response (default: `401 Authentication Required`) while the joined
rejection reasons are recorded in the audit log.

**Security notes:**
- ✅ Basic auth credentials are compared in constant time over SHA-256 hashes
- ✅ `AllowBearerTokenUser` only verifies what its `ParseOptions` say: pass
  `jwt.WithKey(...)` or `jwt.WithKeyProvider(...)`; with no parse options jwx
  refuses to accept tokens, so an unconfigured authenticator fails closed
- ✅ Rejections never trust client input; rejection reasons are logged
  server-side only

### 🔒 Security (`security`)

CORS middleware with secure defaults and preflight handling.

```go
import "github.com/Roshick/go-autumn-web/security"

// CORS with custom configuration
r.Use(security.NewCORSMiddleware(&security.CORSMiddlewareOptions{
    AllowOrigin:      "https://yourdomain.com",
    AllowCredentials: true,
    MaxAge:           3600,
    AdditionalAllowHeaders: []string{"X-Custom-Header"},
}))

// Security defaults (wildcard origin, no credentials)
r.Use(security.NewCORSMiddleware(nil))
```

**Security Features:**
- ✅ Prevents wildcard origin with credentials (security vulnerability)
- ✅ Intercepts only real preflight requests (`OPTIONS` + `Access-Control-Request-Method`); plain `OPTIONS` requests reach your handler
- ✅ Validates `Access-Control-Request-Headers` against the allowed header list (rejects unknown headers with 403)
- ✅ Validates `Access-Control-Request-Method` against the advertised method list (rejects methods like `TRACE` with 403, never caches them)
- ✅ Configurable preflight caching via `Max-Age` (set only on real preflights)
- ✅ Sets `Vary: Origin` when `AllowOrigin` is not the wildcard `*`

### 📝 Logging (`logging`)

Structured logging with context propagation and request/response logging.

```go
import "github.com/Roshick/go-autumn-web/logging"

// Context logger (adds logger to request context)
r.Use(logging.NewContextLoggerMiddleware(nil))

// Request logger (logs all HTTP requests)
r.Use(logging.NewRequestLoggerMiddleware(nil))

// Context cancellation logger
r.Use(logging.NewContextCancellationLoggerMiddleware(&logging.ContextCancellationLoggerMiddlewareOptions{
    Description: "api-server",
}))
```

### 📊 Metrics (`metrics`)

OpenTelemetry metrics integration for monitoring HTTP requests.

```go
import "github.com/Roshick/go-autumn-web/metrics"

// Request metrics (duration, status codes, etc.)
r.Use(metrics.NewRequestMetricsMiddleware(nil))
```

**Metrics Collected:**
- Request duration (histogram)
- HTTP status codes
- Request methods
- URL patterns (from chi router)

### 🔄 Resiliency (`resiliency`)

Timeout handling and panic recovery for robust applications.

```go
import "github.com/Roshick/go-autumn-web/resiliency"

// Panic recovery
r.Use(resiliency.NewPanicRecoveryMiddleware(nil))

```

**Features:**
- ✅ Graceful panic recovery with stack traces

### 🔍 Tracing (`tracing`)

Distributed tracing and request ID propagation.

```go
import "github.com/Roshick/go-autumn-web/tracing"

// Request ID generation and propagation
r.Use(tracing.NewRequestIDHeaderMiddleware(nil))

// Tracing logger integration
r.Use(tracing.NewTracingLoggerMiddleware(nil))

// Request ID in logs
r.Use(tracing.NewRequestIDLoggerMiddleware(nil))
```

### ✅ Validation (`validation`)

Request body and header validation middleware.

```go
import "github.com/Roshick/go-autumn-web/validation"

type UserRequest struct {
    Name  string `json:"name"`
    Email string `json:"email"`
}

// Request body validation
r.Use(validation.NewContextRequestBodyMiddleware[UserRequest](nil))

// Required header validation
r.Use(validation.NewRequiredHeaderMiddleware("Authorization", nil))

// In your handler
func handleUser(w http.ResponseWriter, r *http.Request) {
    user := validation.RequestBodyFromContext[UserRequest](r.Context())
    // Use validated user data
}
```

The request body middleware accepts exactly one JSON value, followed only by
optional whitespace. Trailing JSON values or other data are rejected, and the
configured body-size limit applies to the entire body, including trailing
whitespace.

### 🧪 Testing (`testutils`)

Mock transports and HTTP testing utilities.

```go
import "github.com/Roshick/go-autumn-web/testutils"

func TestAPI(t *testing.T) {
    mockTransport := testutils.NewMockInteractionRoundTripper(t, nil)
    
    // Setup expected interactions
    mockTransport.ExpectRequest(testutils.TestRequest{
        Method: "GET",
        URL:    "https://api.example.com/users",
    }).WillReturnResponse(&testutils.TestResponse{
        Status: 200,
        Body:   `{"users": []}`,
    })
    
    client := &http.Client{Transport: mockTransport}
    // Test your code with the mock client
}
```

## Error Handling

All middleware components provide customizable error responses:

```go
import "github.com/Roshick/go-autumn-web/errors"

// Custom error responses
authMiddleware := auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
    ErrorResponse: errors.NewAuthenticationRequiredResponse(),
})
```

## Configuration

### Recommended Middleware Stack

```go
func SetupMiddleware(r chi.Router) {
    // 1. Panic recovery (outermost)
    r.Use(resiliency.NewPanicRecoveryMiddleware(nil))
    
    // 2. Security headers
    r.Use(security.NewCORSMiddleware(nil))
    
    // 3. Request ID generation
    r.Use(tracing.NewRequestIDHeaderMiddleware(nil))
    
    // 4. Logging setup
    r.Use(logging.NewContextLoggerMiddleware(nil))
    r.Use(tracing.NewRequestIDLoggerMiddleware(nil))
    
    // 5. Metrics collection
    r.Use(metrics.NewRequestMetricsMiddleware(nil))
    
    // 6. Request logging
    r.Use(logging.NewRequestLoggerMiddleware(nil))
	
    
    // 8. Authentication/Authorization (route-specific)
    // Add these to specific route groups as needed
}
```

## Requirements

- Go 1.26.10 or later
- Compatible with `net/http` and `chi` router
- OpenTelemetry for metrics and tracing

When building with Go 1.26, set `GOEXPERIMENT=jsonv2` for the JWT dependencies;
later Go versions enable the required JSON v2 support by default.

## Dependencies

- `github.com/go-chi/chi/v5` - HTTP router
- `github.com/go-chi/render` - Response rendering
- `go.opentelemetry.io/otel` - Observability
- `github.com/lestrrat-go/jwx/v4` - JWT handling
- `github.com/jwx-go/jwkfetch/v4` - JWK Set fetching
- `github.com/StephanHCB/go-autumn-logging` - Logging framework

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.
