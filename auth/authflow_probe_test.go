package auth_test

// PROBE TESTS (temporary): given that NewContextJWTMiddleware is intentionally
// parse-only (validation is the job of AuthorizationMiddleware +
// AllowBearerTokenUser), these probes verify the enforcement path itself:
//
//  1. AllowBearerTokenUser with EMPTY ParseOptions — does it fail closed for
//     attacker tokens (good) or accept them (bug)?
//  2. Same for a legitimately-signed token — is empty opts usable at all?
//  3. Proper verification (WithKey) — attacker key rejected? expired rejected?
//  4. The intended composed flow: AuthorizationMiddleware(verified) in front,
//     ContextJWTMiddleware behind — forged token blocked, valid token OK?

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

const realKey = "super-secret-server-key"

func signedToken(t *testing.T, subject string, key string, expired bool) string {
	t.Helper()
	tok, err := jwt.NewBuilder().Subject(subject).
		Expiration(time.Now().Add(time.Hour)).Build()
	require.NoError(t, err)
	if expired {
		tok, err = jwt.NewBuilder().Subject(subject).
			Expiration(time.Now().Add(-time.Hour)).Build()
		require.NoError(t, err)
	}
	s, err := jwt.Sign(tok, jwt.WithKey(jwa.HS256(), []byte(key)))
	require.NoError(t, err)
	return string(s)
}

func getWithBearer(token string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	return req, rec
}

// Probe 1: empty ParseOptions must NOT accept a token signed with an attacker key.
func TestAllowBearerTokenUser_EmptyParseOptions_AttackerToken(t *testing.T) {
	t.Parallel()
	fn := auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{})
	req, _ := getWithBearer(signedToken(t, "attacker", "attacker-chosen-secret", false))
	accepted := fn(req)
	t.Logf("empty ParseOptions, attacker-keyed token accepted: %v", accepted)
	assert.False(t, accepted, "expected fail-closed for attacker token with empty opts")
}

// Probe 2: empty ParseOptions with a token signed with the real key — is the
// empty-opts configuration usable at all (i.e. does jwx verify by default)?
func TestAllowBearerTokenUser_EmptyParseOptions_RealToken(t *testing.T) {
	t.Parallel()
	fn := auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{})
	req, _ := getWithBearer(signedToken(t, "alice", realKey, false))
	accepted := fn(req)
	t.Logf("empty ParseOptions, real-keyed token accepted: %v", accepted)
	// If this is false, empty opts fail closed but are also unusable —
	// documentation must state that verification options are mandatory.
	_ = accepted
}

// Probe 3: properly-configured verification accepts the real token and
// rejects the attacker-keyed token.
func TestAllowBearerTokenUser_WithKeyConfig(t *testing.T) {
	t.Parallel()
	opts := auth.AllowBearerTokenUserOptions{
		ParseOptions: []jwt.ParseOption{
			jwt.WithKey(jwa.HS256(), []byte(realKey)),
		},
	}
	fn := auth.AllowBearerTokenUser(opts)

	realReq, _ := getWithBearer(signedToken(t, "alice", realKey, false))
	assert.True(t, fn(realReq), "properly keyed token must be accepted")

	attackerReq, _ := getWithBearer(signedToken(t, "attacker", "attacker-chosen-secret", false))
	assert.False(t, fn(attackerReq), "attacker-keyed token must be rejected")

	expiredReq, _ := getWithBearer(signedToken(t, "alice", realKey, true))
	assert.False(t, fn(expiredReq), "expired token must be rejected")
}

// Probe 4: the intended composed flow. AuthorizationMiddleware (verified)
// in front of ContextJWTMiddleware: forged token must be blocked BEFORE the
// handler runs; valid token passes and claims are available.
func TestComposedFlow_AuthorizationPlusContextJWT(t *testing.T) {
	t.Parallel()
	var seenSub any
	handler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		tok := auth.JWTFromContext(req.Context())
		if tok != nil {
			sub, _ := tok.Subject()
			seenSub = sub
		}
		w.WriteHeader(http.StatusOK)
	})

	composed := auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
		AuthorizationFns: []auth.AuthorizationFn{
			auth.AllowBearerTokenUser(auth.AllowBearerTokenUserOptions{
				ParseOptions: []jwt.ParseOption{
					jwt.WithKey(jwa.HS256(), []byte(realKey)),
				},
			}),
		},
		ErrorResponse: weberrors.NewAuthenticationRequiredResponse(),
	})(auth.NewContextJWTMiddleware(nil)(handler))

	// forged token -> blocked at authorization, handler never runs
	forgedReq, forgedRec := getWithBearer(signedToken(t, "attacker", "attacker-chosen-secret", false))
	composed.ServeHTTP(forgedRec, forgedReq)
	require.Equal(t, http.StatusUnauthorized, forgedRec.Code, "forged token must be blocked by AuthorizationMiddleware")
	assert.Nil(t, seenSub, "handler must never run for a forged token")

	// valid token -> passes, claims in context
	goodReq, goodRec := getWithBearer(signedToken(t, "alice", realKey, false))
	composed.ServeHTTP(goodRec, goodReq)
	require.Equal(t, http.StatusOK, goodRec.Code)
	assert.Equal(t, "alice", seenSub)
}
