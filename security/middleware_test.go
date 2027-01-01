//nolint:testpackage // the tests exercise unexported internals of the security package
package security

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultCORSMiddlewareOptions(t *testing.T) {
	t.Parallel()
	opts := DefaultCORSMiddlewareOptions()

	require.NotNil(t, opts)
	assert.Equal(t, "*", opts.AllowOrigin)
	assert.False(t, opts.AllowCredentials) // FIXED: Should be false by default for security
	assert.Equal(t, 3600, opts.MaxAge)
	assert.NotNil(t, opts.AdditionalAllowHeaders)
	assert.NotNil(t, opts.AdditionalExposeHeaders)
}

func TestNewCORSMiddleware(t *testing.T) {
	t.Parallel()
	t.Run("with nil options", func(t *testing.T) {
		t.Parallel()
		middleware := NewCORSMiddleware(nil)
		assert.NotNil(t, middleware)
	})

	t.Run("regular request", func(t *testing.T) {
		t.Parallel()
		opts := DefaultCORSMiddlewareOptions()
		middleware := NewCORSMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		assert.True(t, handlerCalled)
		assert.Equal(t, http.StatusOK, rr.Code)

		// Check CORS headers
		assert.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
		assert.Contains(t, rr.Header().Get("Access-Control-Allow-Methods"), "GET")
		assert.Contains(t, rr.Header().Get("Access-Control-Allow-Methods"), "POST")
		assert.Contains(t, rr.Header().Get("Access-Control-Allow-Headers"), "Accept")
		assert.Contains(t, rr.Header().Get("Access-Control-Allow-Headers"), "Content-Type")
		// FIXED: Credentials should not be set for wildcard origin
		assert.Empty(t, rr.Header().Get("Access-Control-Allow-Credentials"))
		assert.NotEmpty(t, rr.Header().Get("Access-Control-Expose-Headers"))
	})

	t.Run("plain OPTIONS request reaches handler", func(t *testing.T) {
		t.Parallel()
		opts := DefaultCORSMiddlewareOptions()
		middleware := NewCORSMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
		})

		req := httptest.NewRequest(http.MethodOptions, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		// Plain OPTIONS requests (no Access-Control-Request-Method) are not
		// preflights and must fall through to the handler.
		assert.True(t, handlerCalled)
		assert.Empty(t, rr.Header().Get("Access-Control-Max-Age"))
	})

	t.Run("preflight request is answered with 204", func(t *testing.T) {
		t.Parallel()
		opts := DefaultCORSMiddlewareOptions()
		middleware := NewCORSMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
		})

		req := httptest.NewRequest(http.MethodOptions, "/", nil)
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		// Handler should not be called for real preflights
		assert.False(t, handlerCalled)
		assert.Equal(t, http.StatusNoContent, rr.Code)

		// Check CORS headers are still present
		assert.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
		assert.NotEmpty(t, rr.Header().Get("Access-Control-Allow-Methods"))
		assert.Equal(t, "3600", rr.Header().Get("Access-Control-Max-Age"))
	})

	t.Run("preflight with disallowed method is rejected", func(t *testing.T) {
		t.Parallel()
		opts := DefaultCORSMiddlewareOptions()
		middleware := NewCORSMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
		})

		req := httptest.NewRequest(http.MethodOptions, "/", nil)
		req.Header.Set("Access-Control-Request-Method", http.MethodTrace)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		// A method outside the advertised allow list must be rejected with
		// 403, never cached, and never reach the handler.
		assert.False(t, handlerCalled)
		assert.Equal(t, http.StatusForbidden, rr.Code)
		assert.Empty(t, rr.Header().Get("Access-Control-Max-Age"),
			"rejected preflights must not be cached")
	})

	t.Run("preflight method check is case-insensitive", func(t *testing.T) {
		t.Parallel()
		opts := DefaultCORSMiddlewareOptions()
		middleware := NewCORSMiddleware(opts)

		req := httptest.NewRequest(http.MethodOptions, "/", nil)
		req.Header.Set("Access-Control-Request-Method", "patch")
		rr := httptest.NewRecorder()

		middleware(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {})).ServeHTTP(rr, req)

		assert.Equal(t, http.StatusNoContent, rr.Code)
	})

	t.Run("custom origin", func(t *testing.T) {
		t.Parallel()
		opts := &CORSMiddlewareOptions{
			AllowOrigin:             "https://localhost",
			AllowCredentials:        true, // This should work with specific origin
			MaxAge:                  7200,
			AdditionalAllowHeaders:  []string{"X-Custom-Header"},
			AdditionalExposeHeaders: []string{"X-Custom-Response"},
		}
		middleware := NewCORSMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		assert.True(t, handlerCalled)
		assert.Equal(t, http.StatusOK, rr.Code)

		// Check custom headers
		assert.Equal(t, "https://localhost", rr.Header().Get("Access-Control-Allow-Origin"))
		assert.Equal(t, "true", rr.Header().Get("Access-Control-Allow-Credentials")) // Should work with specific origin
		assert.Contains(t, rr.Header().Get("Access-Control-Allow-Headers"), "X-Custom-Header")
		assert.Contains(t, rr.Header().Get("Access-Control-Expose-Headers"), "X-Custom-Response")
	})

	// NEW TEST: Verify security fix for wildcard + credentials
	t.Run("security fix - wildcard origin with credentials should disable credentials", func(t *testing.T) {
		t.Parallel()
		opts := &CORSMiddlewareOptions{
			AllowOrigin:      "*",
			AllowCredentials: true, // This should be automatically disabled
		}
		middleware := NewCORSMiddleware(opts)

		testHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		// Credentials should NOT be set due to security validation
		assert.Empty(t, rr.Header().Get("Access-Control-Allow-Credentials"))
		assert.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
	})
}
