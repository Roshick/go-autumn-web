package tracing_test

// REGRESSION TEST: NewRequestIDHeaderMiddleware must not accept arbitrary
// client-supplied X-Request-ID values. IDs containing control characters
// (e.g. newlines used for log injection) or exceeding the length limit are
// rejected and replaced by a generated ID.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	webtracing "github.com/Roshick/go-autumn-web/tracing"
)

// TestRequestIDHeaderMiddleware_LogInjectionRejected verifies that a
// client-supplied "request ID" containing newlines and fake log lines is
// rejected and replaced by a generated ID.
func TestRequestIDHeaderMiddleware_LogInjectionRejected(t *testing.T) {
	t.Parallel()
	evilID := "abc\n2026-12-17 ERROR injected: admin logged in from 0.0.0.0"

	var seenID *string
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		seenID = webtracing.RequestIDFromContext(req.Context())
		w.WriteHeader(http.StatusOK)
	})

	mw := webtracing.NewRequestIDHeaderMiddleware(nil)(h)
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Request-ID", evilID)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	// The evil ID must NOT be echoed back or placed into the context...
	echoed := rec.Header().Get("X-Request-ID")
	assert.NotEqual(t, evilID, echoed, "log-injection ID must not be echoed")
	assert.NotContains(t, echoed, "\n")
	require.NotNil(t, seenID)
	assert.NotEqual(t, evilID, *seenID, "log-injection ID must not reach the context")

	// ...instead a freshly generated ID is used.
	assert.Equal(t, echoed, *seenID, "echoed header and context ID must match")
	assert.NotEmpty(t, *seenID)
	assert.NotContains(t, *seenID, "\n")
	assert.LessOrEqual(t, len(*seenID), 256, "generated ID must be bounded")
}

// TestRequestIDHeaderMiddleware_UnboundedLengthRejected verifies that an
// oversized (1 MiB) client-supplied request ID is rejected and replaced by a
// generated ID.
func TestRequestIDHeaderMiddleware_UnboundedLengthRejected(t *testing.T) {
	t.Parallel()
	bigID := strings.Repeat("A", 1<<20) // 1 MiB

	var seenLen int
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		id := webtracing.RequestIDFromContext(req.Context())
		if id != nil {
			seenLen = len(*id)
		}
		w.WriteHeader(http.StatusOK)
	})

	mw := webtracing.NewRequestIDHeaderMiddleware(nil)(h)
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Request-ID", bigID)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	assert.NotEqual(t, 1<<20, seenLen, "1 MiB request ID must be rejected")
	assert.Less(t, seenLen, 512, "context ID must be bounded")
	assert.Less(t, len(rec.Header().Get("X-Request-ID")), 512, "echoed header must be bounded")
}

// TestRequestIDHeaderMiddleware_ValidIDAccepted verifies that a normal,
// client-supplied ID still passes through unchanged (no regression).
func TestRequestIDHeaderMiddleware_ValidIDAccepted(t *testing.T) {
	t.Parallel()
	goodID := "6f1a2b3c-4d5e-6f7a-8b9c-0d1e2f3a4b5c"

	var seenID *string
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		seenID = webtracing.RequestIDFromContext(req.Context())
		w.WriteHeader(http.StatusOK)
	})

	mw := webtracing.NewRequestIDHeaderMiddleware(nil)(h)
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set("X-Request-ID", goodID)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	assert.Equal(t, goodID, rec.Header().Get("X-Request-ID"), "valid ID should be echoed")
	require.NotNil(t, seenID)
	assert.Equal(t, goodID, *seenID, "valid ID should reach the context")
}
