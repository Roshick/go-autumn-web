package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"

	aulogging "github.com/StephanHCB/go-autumn-logging"
	"github.com/go-chi/render"
	"github.com/lestrrat-go/jwx/v4/jwt"

	weberrors "github.com/Roshick/go-autumn-web/errors"
	"github.com/Roshick/go-autumn-web/header"
	"github.com/Roshick/go-autumn-web/logging"
)

// Authenticator validates a request and returns the Principal it
// authenticates, or an error explaining why it rejected the request.
// NewAuthorizationMiddleware tries each configured Authenticator in order,
// stores the first successful Principal in the request context, and calls
// the next handler. Validation and context injection are one step: there is
// no second middleware to re-parse an accepted token, and the principal in
// the context is by construction the one that was just verified.
type Authenticator func(req *http.Request) (*Principal, error)

// errNoCredentialsFound is the rejection reason reported when a request
// carries no credentials of the type an Authenticator handles (e.g. no
// Authorization header, or a header with an unsupported scheme).
var errNoCredentialsFound = errors.New("no credentials found")

type AllowBasicAuthUserOptions struct {
	Username string
	Password string
}

// AllowBasicAuthUser returns an Authenticator that accepts HTTP basic
// authentication with the configured username and password, and
// authenticates the request as a Principal whose Subject is the username.
//
// The comparison runs in constant time over SHA-256 hashes of both the
// expected and presented credentials. Requests with an empty username or
// password are rejected.
func AllowBasicAuthUser(options AllowBasicAuthUserOptions) Authenticator {
	return func(req *http.Request) (*Principal, error) {
		username, password, ok := req.BasicAuth()
		if !ok {
			return nil, errNoCredentialsFound
		}
		if username == "" || password == "" {
			return nil, errors.New("empty basic auth credentials")
		}

		expectedUsernameHash := sha256.Sum256([]byte(options.Username))
		expectedPasswordHash := sha256.Sum256([]byte(options.Password))

		usernameHash := sha256.Sum256([]byte(username))
		passwordHash := sha256.Sum256([]byte(password))

		usernameMatch := subtle.ConstantTimeCompare(expectedUsernameHash[:], usernameHash[:]) == 1
		passwordMatch := subtle.ConstantTimeCompare(expectedPasswordHash[:], passwordHash[:]) == 1

		if !usernameMatch || !passwordMatch {
			return nil, errors.New("basic auth credentials do not match")
		}

		return &Principal{Subject: username}, nil
	}
}

type AllowBearerTokenUserOptions struct {
	ParseOptions []jwt.ParseOption
}

// AllowBearerTokenUser returns an Authenticator that parses the bearer token
// of the request with the given parse options and authenticates the request
// as a Principal whose Subject is the token's "sub" claim and whose JWT is
// the parsed token.
//
// Whether the token is cryptographically verified depends entirely on the
// given ParseOptions: pass jwt.WithKey or jwt.WithKeyProvider to verify
// signatures. With no ParseOptions the token is only parsed, not verified,
// so untrusted clients could forge identities. The middleware fails closed
// when a verifying Authenticator rejects the token.
func AllowBearerTokenUser(opts AllowBearerTokenUserOptions) Authenticator {
	return func(req *http.Request) (*Principal, error) {
		if req.Header.Get(header.Authorization) == "" {
			return nil, errNoCredentialsFound
		}

		token, err := jwt.ParseRequest(req, opts.ParseOptions...)
		if err != nil {
			return nil, fmt.Errorf("bearer token rejected: %w", err)
		}

		subject, _ := token.Subject()
		return &Principal{Subject: subject, JWT: token}, nil
	}
}

// RejectAll returns an Authenticator that rejects every request. It exists
// so that DefaultAuthorizationMiddlewareOptions can fail closed when no
// Authenticators are configured.
func RejectAll() Authenticator {
	return func(_ *http.Request) (*Principal, error) {
		return nil, errors.New("all authentication methods rejected")
	}
}

type AuthorizationMiddlewareOptions struct {
	Authenticators []Authenticator
	ErrorResponse  render.Renderer
}

func DefaultAuthorizationMiddlewareOptions() *AuthorizationMiddlewareOptions {
	return &AuthorizationMiddlewareOptions{
		Authenticators: []Authenticator{RejectAll()},
		ErrorResponse:  weberrors.NewAuthenticationRequiredResponse(),
	}
}

// withAuthorizationMiddlewareDefaults returns an options struct that is never
// nil and whose unset fields fall back to the defaults. Without this, a
// caller-supplied struct with a nil ErrorResponse would panic on the first
// rejected request (render.Render on a nil Renderer).
func withAuthorizationMiddlewareDefaults(opts *AuthorizationMiddlewareOptions) *AuthorizationMiddlewareOptions {
	defaults := DefaultAuthorizationMiddlewareOptions()
	if opts == nil {
		return defaults
	}
	effective := *opts
	if len(effective.Authenticators) == 0 {
		effective.Authenticators = defaults.Authenticators
	}
	if effective.ErrorResponse == nil {
		effective.ErrorResponse = defaults.ErrorResponse
	}
	return &effective
}

// NewAuthorizationMiddleware returns middleware that authenticates requests
// with pluggable Authenticators and makes the authenticated identity
// available to downstream handlers via PrincipalFromContext.
//
// The middleware fails closed: when every Authenticator rejects the request
// (including an Authenticator that returns (nil, nil), which is treated as
// a rejection), the request is rejected and the joined rejection reasons are
// recorded in the audit log.
//
// # Example
//
//	r.Use(auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
//	    Authenticators: []auth.Authenticator{
//	        auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
//	            ParseOptions: []jwt.ParseOption{jwt.WithKey(jwa.HS256(), key)},
//	        }),
//	        auth.AllowBasicAuthUser(auth.AllowBasicAuthUserOptions{
//	            Username: "admin",
//	            Password: os.Getenv("ADMIN_PASSWORD"),
//	        }),
//	    },
//	}))
//	// handlers then call auth.PrincipalFromContext(req.Context())
func NewAuthorizationMiddleware(opts *AuthorizationMiddlewareOptions) func(next http.Handler) http.Handler {
	opts = withAuthorizationMiddlewareDefaults(opts)

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			var reasons []error
			for _, authenticator := range opts.Authenticators {
				principal, err := authenticator(req)
				if err != nil {
					reasons = append(reasons, err)
					continue
				}
				if principal == nil {
					// Fail closed: an Authenticator that returns no
					// principal without an error did not authenticate.
					reasons = append(reasons, errors.New("authenticator returned no principal"))
					continue
				}
				next.ServeHTTP(w, req.WithContext(ContextWithPrincipal(req.Context(), *principal)))
				return
			}
			logAuthorizationFailure(req, errors.Join(reasons...))
			if innerErr := render.Render(w, req, opts.ErrorResponse); innerErr != nil {
				panic(innerErr)
			}
		}
		return http.HandlerFunc(fn)
	}
}

// logAuthorizationFailure records an audit log entry for a request that
// failed all configured Authenticators. The entry carries the joined
// rejection reasons so operators can tell (for example) a missing credential
// from a failed signature check.
//
// Note: there is no built-in rate limiting; deployments that need to protect
// their logging pipeline from auth-failure floods should apply a rate
// limiter (e.g. middleware from go-chi or go-autumn) in front of this
// middleware.
func logAuthorizationFailure(req *http.Request, reasons error) {
	aulogging.Logger.Ctx(req.Context()).Warn().
		With(logging.LogFieldRequestMethod, req.Method).
		With(logging.LogFieldURLPath, req.URL.Path).
		With(logging.LogFieldUserAgent, req.UserAgent()).
		With(logging.LogFieldReason, reasons.Error()).
		Print("authorization failed")
}
