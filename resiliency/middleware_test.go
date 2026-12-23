//nolint:testpackage // the tests exercise unexported internals of the resiliency package
package resiliency

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultPanicRecoveryMiddlewareOptions(t *testing.T) {
	t.Parallel()
	opts := DefaultPanicRecoveryMiddlewareOptions()

	require.NotNil(t, opts)
	assert.NotNil(t, opts.ErrorResponse)
}

func TestNewPanicRecoveryMiddleware(t *testing.T) {
	t.Parallel()
	t.Run("with nil options", func(t *testing.T) {
		t.Parallel()
		middleware := NewPanicRecoveryMiddleware(nil)
		assert.NotNil(t, middleware)
	})

	t.Run("normal request without panic", func(t *testing.T) {
		t.Parallel()
		opts := DefaultPanicRecoveryMiddlewareOptions()
		middleware := NewPanicRecoveryMiddleware(opts)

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
	})

	t.Run("panic recovery", func(t *testing.T) {
		t.Parallel()
		opts := DefaultPanicRecoveryMiddlewareOptions()
		middleware := NewPanicRecoveryMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
			panic("test panic")
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		// This should not panic, should be recovered
		assert.NotPanics(t, func() {
			middleware(testHandler).ServeHTTP(rr, req)
		})

		assert.True(t, handlerCalled)
		assert.Equal(t, http.StatusInternalServerError, rr.Code)
	})

	t.Run("zero-valued options use the default error response", func(t *testing.T) {
		t.Parallel()
		middleware := NewPanicRecoveryMiddleware(&PanicRecoveryMiddlewareOptions{})
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			panic("test panic")
		})
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		assert.NotPanics(t, func() {
			middleware(testHandler).ServeHTTP(rr, req)
		})
		assert.Equal(t, http.StatusInternalServerError, rr.Code)
	})

	t.Run("http.ErrAbortHandler aborts the HTTP connection", func(t *testing.T) {
		t.Parallel()
		middleware := NewPanicRecoveryMiddleware(nil)
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			panic(http.ErrAbortHandler)
		})
		server := httptest.NewServer(middleware(testHandler))
		defer server.Close()

		_, err := server.Client().Get(server.URL)
		require.Error(t, err, "net/http must observe ErrAbortHandler and abort the response")
	})
}
