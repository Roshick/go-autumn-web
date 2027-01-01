package auth_test

// Tests for the bearer-token authentication flow: AllowBearerTokenUser
// validates the token and produces the Principal, and
// NewAuthorizationMiddleware places it into the request context in the same
// step. These tests replace the former temporary probe tests for the
// (removed) ContextJWTMiddleware composition.

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Roshick/go-autumn-web/auth"
	weberrors "github.com/Roshick/go-autumn-web/errors"
)

const serverKey = "super-secret-server-key"

func signedToken(t *testing.T, subject string, key string, expired bool) string {
	t.Helper()
	expiration := time.Now().Add(time.Hour)
	if expired {
		expiration = time.Now().Add(-time.Hour)
	}
	tok, err := jwt.NewBuilder().Subject(subject).
		Expiration(expiration).
		Build()
	require.NoError(t, err)
	s, err := jwt.Sign(tok, jwt.WithKey(jwa.HS256(), []byte(key)))
	require.NoError(t, err)
	return string(s)
}

func getWithBearer(token string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

func bearerMiddleware() func(next http.Handler) http.Handler {
	return auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
		Authenticators: []auth.Authenticator{
			auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
				ParseOptions: []jwt.ParseOption{
					jwt.WithKey(jwa.HS256(), []byte(serverKey)),
				},
			}),
		},
		ErrorResponse: weberrors.NewAuthenticationRequiredResponse(),
	})
}

func TestBearerToken_PutsPrincipalInHandlerContext(t *testing.T) {
	t.Parallel()

	var seen *auth.Principal
	handler := bearerMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		seen = auth.PrincipalFromContext(req.Context())
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, getWithBearer(signedToken(t, "alice", serverKey, false)))

	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, seen, "handler must see the principal placed by the middleware")
	assert.Equal(t, "alice", seen.Subject)
	require.NotNil(t, seen.JWT, "bearer authentication must expose the verified token")
	seenSub, ok := seen.JWT.Subject()
	require.True(t, ok)
	assert.Equal(t, "alice", seenSub)
}

func TestBearerToken_ForgedSignatureRejected(t *testing.T) {
	t.Parallel()

	handlerCalled := false
	handler := bearerMiddleware()(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		handlerCalled = true
	}))

	// Token signed with an attacker-chosen key: signature verification fails.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, getWithBearer(signedToken(t, "attacker", "attacker-chosen-secret", false)))

	assert.False(t, handlerCalled, "forged token must be blocked before the handler runs")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestBearerToken_ExpiredTokenRejected(t *testing.T) {
	t.Parallel()

	handlerCalled := false
	handler := bearerMiddleware()(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		handlerCalled = true
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, getWithBearer(signedToken(t, "alice", serverKey, true)))

	assert.False(t, handlerCalled)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestBearerToken_NoAuthorizationHeaderRejected(t *testing.T) {
	t.Parallel()

	handlerCalled := false
	handler := bearerMiddleware()(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		handlerCalled = true
	}))

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.False(t, handlerCalled)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestBearerToken_EmptyParseOptionsFailClosed(t *testing.T) {
	t.Parallel()
	// Without a verification key, jwx must not accept attacker tokens; an
	// unconfigured AllowBearerTokenUser therefore fails closed rather than
	// becoming an identity-forgery hole.
	authenticator := auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{})

	principal, err := authenticator(getWithBearer(signedToken(t, "attacker", "attacker-chosen-secret", false)))
	require.Error(t, err)
	assert.Nil(t, principal)
}

func TestPrincipalFromContext_Absent(t *testing.T) {
	t.Parallel()
	assert.Nil(t, auth.PrincipalFromContext(t.Context()),
		"no principal expected without an authorization middleware")
}

func TestBasicAndBearerAuthenticatorsComposed(t *testing.T) {
	t.Parallel()

	var seen *auth.Principal
	handler := auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
		Authenticators: []auth.Authenticator{
			auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
				ParseOptions: []jwt.ParseOption{
					jwt.WithKey(jwa.HS256(), []byte(serverKey)),
				},
			}),
			auth.AllowBasicAuthUser(auth.AllowBasicAuthUserOptions{
				Username: "admin",
				Password: "s3cret",
			}),
		},
		ErrorResponse: weberrors.NewAuthenticationRequiredResponse(),
	})(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		seen = auth.PrincipalFromContext(req.Context())
		w.WriteHeader(http.StatusOK)
	}))

	bearerReq := getWithBearer(signedToken(t, "alice", serverKey, false))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, bearerReq)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, seen)
	assert.Equal(t, "alice", seen.Subject)

	basicReq := httptest.NewRequest(http.MethodGet, "/protected", nil)
	basicReq.SetBasicAuth("admin", "s3cret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, basicReq)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, seen)
	assert.Equal(t, "admin", seen.Subject)
	assert.Nil(t, seen.JWT)

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/protected", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}
