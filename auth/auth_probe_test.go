package auth_test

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
)

// Documents intended behavior: NewContextJWTMiddleware parses with
// jwt.WithVerify(false), so it places the token's claims into the request
// context WITHOUT verifying the signature. This is by design — verification
// is the job of AuthorizationMiddleware + AllowBearerTokenUser with
// jwt.WithKey/WithKeyProvider, and the composition fails closed (see
// authflow_probe_test.go). Never use ContextJWTMiddleware alone for trust
// decisions.
func TestContextJWTMiddleware_ArbitrarySignatureAccepted(t *testing.T) {
	t.Parallel()
	tok, err := jwt.NewBuilder().
		Subject("attacker").
		Build()
	require.NoError(t, err)

	// Sign with a secret the attacker made up — server has no idea about this key.
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.HS256(), []byte("attacker-chosen-secret")))
	require.NoError(t, err)

	middleware := auth.NewContextJWTMiddleware(nil)
	var seenSub string
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctxTok := auth.JWTFromContext(r.Context())
		if ctxTok != nil {
			subj, _ := ctxTok.Subject()
			seenSub = subj
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	t.Logf("status=%d, subject-in-context=%q", w.Result().StatusCode, seenSub)
	assert.Equal(t, http.StatusOK, w.Result().StatusCode)
	assert.Equal(t, "attacker", seenSub,
		"UNVERIFIED token with attacker-chosen signature was accepted into request context")
}

// Empirical test: an alg=none (completely unsigned) token is also accepted.
func TestContextJWTMiddleware_AlgNoneAccepted(t *testing.T) {
	t.Parallel()
	tok, err := jwt.NewBuilder().Subject("nobody").Build()
	require.NoError(t, err)

	signed, err := jwt.Sign(tok, jwt.WithInsecureNoSignature())
	require.NoError(t, err)

	var seen bool
	middleware := auth.NewContextJWTMiddleware(nil)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.JWTFromContext(r.Context()) != nil {
			seen = true
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	t.Logf("alg=none token: status=%d accepted-into-context=%v", w.Result().StatusCode, seen)
	// alg=none tokens are accepted by the parse-only middleware by design.
	// Safety comes from composition: a verifying AuthorizationMiddleware in
	// front of this middleware rejects unsigned tokens (authflow_probe_test.go
	// proves the composed pipeline fails closed). The doc comment on
	// NewContextJWTMiddleware and the README spell this out.
	assert.True(t, seen, "parse-only behavior: alg=none token accepted into context (verify before trusting!)")
}

// Empirical test: even a properly SIGNED but EXPIRED token is accepted.
func TestContextJWTMiddleware_ExpiredTokenAccepted(t *testing.T) {
	t.Parallel()
	tok, err := jwt.NewBuilder().
		Subject("user").
		Expiration(time.Now().Add(-24 * time.Hour)).
		Build()
	require.NoError(t, err)

	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.HS256(), []byte("server-secret")))
	require.NoError(t, err)

	var seen bool
	middleware := auth.NewContextJWTMiddleware(nil)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.JWTFromContext(r.Context()) != nil {
			seen = true
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+string(signed))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	t.Logf("expired token: status=%d accepted-into-context=%v", w.Result().StatusCode, seen)
	assert.False(t, seen, "expired token was accepted into request context")
}

// Informational: middleware passes through silently when no Authorization header,
// leaving no token in context (downstream must nil-check).
func TestContextJWTMiddleware_NoHeaderPassthrough(t *testing.T) {
	t.Parallel()
	middleware := auth.NewContextJWTMiddleware(nil)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Nil(t, auth.JWTFromContext(r.Context()), "no token expected in context")
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Result().StatusCode)
}

// Timing check for basic auth: username enumeration via timing.
func TestAllowBasicAuthUser_TimingAttackUsernameEnumeration(t *testing.T) {
	t.Parallel()
	authFn := auth.AllowBasicAuthUser(auth.AllowBasicAuthUserOptions{
		Username: "admin",
		Password: "secret123",
	})

	reqGood := httptest.NewRequest(http.MethodGet, "/", nil)
	reqGood.SetBasicAuth("admin", "wrongpassword")

	reqBadUser := httptest.NewRequest(http.MethodGet, "/", nil)
	reqBadUser.SetBasicAuth("nonexistent", "wrongpassword")

	timeIt := func(req *http.Request) time.Duration {
		start := time.Now()
		for range 10000 {
			authFn(req)
		}
		return time.Since(start)
	}

	// warm up
	timeIt(reqGood)
	timeIt(reqBadUser)

	d1 := timeIt(reqGood)
	d2 := timeIt(reqBadUser)
	t.Logf("correct-username: %v, wrong-username: %v", d1, d2)

	// Informational only; sha256 hashing of both sides should keep timings close.
}
