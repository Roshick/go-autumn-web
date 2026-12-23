//nolint:testpackage // the tests exercise unexported internals of the logging package
package logging

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultContextLoggerMiddlewareOptions(t *testing.T) {
	t.Parallel()
	opts := DefaultContextLoggerMiddlewareOptions()
	require.NotNil(t, opts)
}

func TestNewContextLoggerMiddleware(t *testing.T) {
	t.Parallel()
	t.Run("with nil options", func(t *testing.T) {
		t.Parallel()
		middleware := NewContextLoggerMiddleware(nil)
		assert.NotNil(t, middleware)
	})

	t.Run("middleware execution", func(t *testing.T) {
		t.Parallel()
		opts := DefaultContextLoggerMiddlewareOptions()
		middleware := NewContextLoggerMiddleware(opts)

		handlerCalled := false
		receivedContexts := make([]context.Context, 0, 1)
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handlerCalled = true
			receivedContexts = append(receivedContexts, r.Context())
			w.WriteHeader(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		assert.True(t, handlerCalled)
		require.Len(t, receivedContexts, 1)
		assert.NotNil(t, receivedContexts[0])
		assert.Equal(t, http.StatusOK, rr.Code)
	})
}

func TestDefaultContextCancellationLoggerMiddlewareOptions(t *testing.T) {
	t.Parallel()
	opts := DefaultContextCancellationLoggerMiddlewareOptions()

	require.NotNil(t, opts)
	assert.Equal(t, "default", opts.Description)
}

func TestNewContextCancellationLoggerMiddleware(t *testing.T) {
	t.Parallel()
	t.Run("with nil options", func(t *testing.T) {
		t.Parallel()
		middleware := NewContextCancellationLoggerMiddleware(nil)
		assert.NotNil(t, middleware)
	})

	t.Run("middleware execution", func(t *testing.T) {
		t.Parallel()
		opts := &ContextCancellationLoggerMiddlewareOptions{
			Description: "test middleware",
		}
		middleware := NewContextCancellationLoggerMiddleware(opts)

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
}
