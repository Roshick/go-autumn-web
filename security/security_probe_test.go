package security_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Roshick/go-autumn-web/security"
)

// Test: CORS wildcard origin with credentials vulnerability.
func TestCORSMiddleware_WildcardWithCredentials(t *testing.T) {
	t.Parallel()
	// Test case: User accidentally sets both wildcard and credentials
	opts := &security.CORSMiddlewareOptions{
		AllowOrigin:      "*",
		AllowCredentials: true, // This should be rejected/fixed
	}

	middleware := security.NewCORSMiddleware(opts)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	// The middleware should fix this by disabling credentials
	resp := w.Result()

	// Check that credentials header is NOT set when origin is wildcard
	credsHeader := resp.Header.Get("Access-Control-Allow-Credentials")
	assert.Empty(t, credsHeader, "Credentials should not be allowed with wildcard origin")
}

// Test: CORS doesn't validate origin properly.
func TestCORSMiddleware_OriginReflection(t *testing.T) {
	t.Parallel()
	opts := &security.CORSMiddlewareOptions{
		AllowOrigin: "https://trusted.com",
	}

	middleware := security.NewCORSMiddleware(opts)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Test with an untrusted origin
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://evil.com")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	resp := w.Result()

	// The middleware should only return the configured origin, not reflect arbitrary origins
	// This is a potential issue if the middleware reflects the Origin header
	originHeader := resp.Header.Get("Access-Control-Allow-Origin")
	assert.Equal(t, "https://trusted.com", originHeader)
}

// Test: Vary: Origin is set when the allowed origin is not a constant
// wildcard, so shared caches do not serve one origin's response to another.
func TestCORSMiddleware_VaryOriginForNonWildcard(t *testing.T) {
	t.Parallel()
	opts := &security.CORSMiddlewareOptions{
		AllowOrigin: "https://trusted.com",
	}

	middleware := security.NewCORSMiddleware(opts)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	resp := w.Result()

	assert.Contains(t, resp.Header.Values("Vary"), "Origin",
		"non-wildcard AllowOrigin requires Vary: Origin for correct cache semantics")
}

// Test: A constant wildcard response is origin-independent, so no Vary
// header is needed (avoids pointless cache fragmentation).
func TestCORSMiddleware_NoVaryForWildcard(t *testing.T) {
	t.Parallel()
	opts := &security.CORSMiddlewareOptions{
		AllowOrigin: "*",
	}

	middleware := security.NewCORSMiddleware(opts)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	resp := w.Result()

	assert.NotContains(t, resp.Header.Values("Vary"), "Origin",
		"wildcard AllowOrigin does not vary per origin")
}

// Test: Preflight requests validate Access-Control-Request-Headers against
// the allowed list instead of blindly returning 204.
func TestCORSMiddleware_PreflightHeaderValidation(t *testing.T) {
	t.Parallel()
	opts := &security.CORSMiddlewareOptions{
		AllowOrigin:            "*",
		MaxAge:                 3600,
		AdditionalAllowHeaders: []string{"X-Custom-Auth"},
	}

	handlerCalled := false
	middleware := security.NewCORSMiddleware(opts)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		handlerCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("allowed requested headers are approved", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodOptions, "/", nil)
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "X-Custom-Auth, Accept")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		resp := w.Result()
		assert.Equal(t, http.StatusNoContent, resp.StatusCode)
		assert.Contains(t, resp.Header.Get("Access-Control-Allow-Headers"), "X-Custom-Auth")
		assert.NotEmpty(t, resp.Header.Get("Access-Control-Max-Age"),
			"real preflights may be cached via Max-Age")
		assert.False(t, handlerCalled)
	})

	t.Run("disallowed requested header is rejected", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodOptions, "/", nil)
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "X-Custom-Auth, X-Unauthorized-Header")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		resp := w.Result()
		assert.Equal(t, http.StatusForbidden, resp.StatusCode,
			"preflight with a header outside the allow list must be rejected")
		assert.Empty(t, resp.Header.Get("Access-Control-Max-Age"),
			"rejected preflights must not be cached")
	})

	t.Run("validation is case-insensitive", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodOptions, "/", nil)
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", "x-custom-auth")
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		assert.Equal(t, http.StatusNoContent, w.Result().StatusCode)
	})
}

// Test: Only real preflights (OPTIONS + Access-Control-Request-Method) are
// intercepted; plain OPTIONS requests fall through to the handler.
func TestCORSMiddleware_PlainOptionsReachesHandler(t *testing.T) {
	t.Parallel()
	opts := &security.CORSMiddlewareOptions{
		AllowOrigin: "*",
	}

	handlerCalled := false
	middleware := security.NewCORSMiddleware(opts)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		handlerCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodOptions, "/", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	resp := w.Result()
	assert.True(t, handlerCalled, "plain OPTIONS requests must reach the handler")
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Empty(t, resp.Header.Get("Access-Control-Max-Age"),
		"Max-Age must only be set for real preflights")
}

// Test: A real preflight is answered with 204 No Content.
func TestCORSMiddleware_PreflightStatusCode(t *testing.T) {
	t.Parallel()
	opts := &security.CORSMiddlewareOptions{
		AllowOrigin: "*",
	}

	middleware := security.NewCORSMiddleware(opts)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodOptions, "/", nil)
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	resp := w.Result()
	assert.Equal(t, http.StatusNoContent, resp.StatusCode)
}
