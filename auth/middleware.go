package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	aulogging "github.com/StephanHCB/go-autumn-logging"
	"github.com/go-chi/render"
	"github.com/lestrrat-go/jwx/v4/jwt"

	weberrors "github.com/Roshick/go-autumn-web/errors"
	"github.com/Roshick/go-autumn-web/header"
	"github.com/Roshick/go-autumn-web/logging"
)

// AuthorizationMiddleware //

type AuthorizationFn func(*http.Request) bool

type AllowBasicAuthUserOptions struct {
	Username string
	Password string
}

func AllowBasicAuthUser(options AllowBasicAuthUserOptions) AuthorizationFn {
	isBasicAuthUserCredentials := func(username string, password string) bool {
		if username == "" || password == "" {
			return false
		}

		expectedUsernameHash := sha256.Sum256([]byte(options.Username))
		expectedPasswordHash := sha256.Sum256([]byte(options.Password))

		usernameHash := sha256.Sum256([]byte(username))
		passwordHash := sha256.Sum256([]byte(password))

		usernameMatch := subtle.ConstantTimeCompare(expectedUsernameHash[:], usernameHash[:]) == 1
		passwordMatch := subtle.ConstantTimeCompare(expectedPasswordHash[:], passwordHash[:]) == 1

		return usernameMatch && passwordMatch
	}

	return func(req *http.Request) bool {
		username, password, ok := req.BasicAuth()
		if !ok {
			return false
		}
		return isBasicAuthUserCredentials(username, password)
	}
}

type AllowBearerTokenUserOptions struct {
	ParseOptions []jwt.ParseOption
}

func AllowBearerTokenUser(opts AllowBearerTokenUserOptions) AuthorizationFn {
	return func(req *http.Request) bool {
		_, err := jwt.ParseRequest(req, opts.ParseOptions...)
		return err == nil
	}
}

func RejectAll() AuthorizationFn {
	return func(_ *http.Request) bool {
		return false
	}
}

type AuthorizationMiddlewareOptions struct {
	AuthorizationFns []AuthorizationFn
	ErrorResponse    render.Renderer
}

func DefaultAuthorizationMiddlewareOptions() *AuthorizationMiddlewareOptions {
	return &AuthorizationMiddlewareOptions{
		AuthorizationFns: []AuthorizationFn{RejectAll()},
		ErrorResponse:    weberrors.NewAuthenticationRequiredResponse(),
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
	if len(effective.AuthorizationFns) == 0 {
		effective.AuthorizationFns = defaults.AuthorizationFns
	}
	if effective.ErrorResponse == nil {
		effective.ErrorResponse = defaults.ErrorResponse
	}
	return &effective
}

func NewAuthorizationMiddleware(opts *AuthorizationMiddlewareOptions) func(next http.Handler) http.Handler {
	opts = withAuthorizationMiddlewareDefaults(opts)

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			for _, authFn := range opts.AuthorizationFns {
				if authFn(req) {
					next.ServeHTTP(w, req)
					return
				}
			}
			logAuthorizationFailure(req)
			if err := render.Render(w, req, opts.ErrorResponse); err != nil {
				panic(err)
			}
		}
		return http.HandlerFunc(fn)
	}
}

// logAuthorizationFailure records an audit log entry for a request that
// failed all authorization functions.
//
// Notes:
//   - The entry carries no failure reason: AuthorizationFn returns only a
//     bool, so individual AuthorizationFn implementations cannot (without a
//     signature change) surface why they rejected the request.
//   - There is no built-in rate limiting; deployments that need to protect
//     their logging pipeline from auth-failure floods should apply a rate
//     limiter (e.g. middleware from go-chi or go-autumn) in front of this
//     middleware.
func logAuthorizationFailure(req *http.Request) {
	aulogging.Logger.Ctx(req.Context()).Warn().
		With(logging.LogFieldRequestMethod, req.Method).
		With(logging.LogFieldURLPath, req.URL.Path).
		With(logging.LogFieldUserAgent, req.UserAgent()).
		Print("authorization failed")
}

// ContextJWTMiddleware parses the bearer token of a request and puts the
// resulting JWT into the request context (see ContextWithJWT and
// JWTFromContext).

// ContextJWTMiddleware //

// ContextJWTMiddlewareOptions configures ContextJWTMiddleware.
//
// # Security: this middleware intentionally does NOT verify the token
//
// It parses with jwt.WithVerify(false) by design: cryptographic verification
// is the responsibility of AuthorizationMiddleware combined with a verifying
// AuthorizationFn such as AllowBearerTokenUser with jwt.WithKey or
// jwt.WithKeyProvider parse options. The intended composition fails closed:
//
//	r.Use(auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
//	    AuthorizationFns: []auth.AuthorizationFn{
//	        auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
//	            ParseOptions: []jwt.ParseOption{jwt.WithKey(jwa.HS256(), key)},
//	        }),
//	    },
//	}))
//	r.Use(auth.NewContextJWTMiddleware(nil))
//	// handlers then call auth.JWTFromContext(req.Context())
//
// Because the verifying middleware runs first, any request whose token
// cannot be cryptographically verified is rejected before reaching handlers,
// so claims read from the context are verified.
//
// DO NOT use NewContextJWTMiddleware on its own for authorization or trust
// decisions: used alone it places unverified claims (including forged
// signatures and alg=none tokens) into the request context. It exists solely
// to avoid re-parsing an already verified token. Note that jwx still
// enforces time-based claims (e.g. "exp") even with WithVerify(false), so an
// expired token is rejected by this middleware even when unverified.
type ContextJWTMiddlewareOptions struct {
	ErrorResponse render.Renderer
}

func DefaultContextJWTMiddlewareOptions() *ContextJWTMiddlewareOptions {
	return &ContextJWTMiddlewareOptions{
		ErrorResponse: weberrors.NewAuthenticationRequiredResponse(),
	}
}

// withContextJWTMiddlewareDefaults returns an options struct that is never
// nil and whose unset fields fall back to the defaults. Without this, a
// caller-supplied struct with a nil ErrorResponse would panic on the first
// unparseable token (render.Render on a nil Renderer).
func withContextJWTMiddlewareDefaults(opts *ContextJWTMiddlewareOptions) *ContextJWTMiddlewareOptions {
	defaults := DefaultContextJWTMiddlewareOptions()
	if opts == nil {
		return defaults
	}
	effective := *opts
	if effective.ErrorResponse == nil {
		effective.ErrorResponse = defaults.ErrorResponse
	}
	return &effective
}

func NewContextJWTMiddleware(opts *ContextJWTMiddlewareOptions) func(next http.Handler) http.Handler {
	opts = withContextJWTMiddlewareDefaults(opts)

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			authorization := req.Header.Get(header.Authorization)
			if authorization == "" || !strings.HasPrefix(authorization, "Bearer ") {
				next.ServeHTTP(w, req)
				return
			}

			token, err := jwt.ParseRequest(req, jwt.WithVerify(false))
			if err != nil {
				if innerErr := render.Render(w, req, opts.ErrorResponse); innerErr != nil {
					panic(innerErr)
				}
				return
			}
			next.ServeHTTP(w, req.WithContext(ContextWithJWT(req.Context(), token)))
		}
		return http.HandlerFunc(fn)
	}
}
