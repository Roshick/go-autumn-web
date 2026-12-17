package validation_test

// REGRESSION TEST: ContextRequestBodyMiddleware must enforce a request body
// size limit. Oversized bodies are rejected instead of being fully decoded
// (previously there was no limit at all — a multi-megabyte payload was read,
// decoded, and placed into the request context).

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	webvalidation "github.com/Roshick/go-autumn-web/validation"
	"github.com/stretchr/testify/assert"
)

type probeBody struct {
	Data string `json:"data"`
}

// TestContextRequestBodyMiddleware_OversizedBodyRejected verifies that a body
// larger than the default limit (1 MiB) is rejected with a 4xx error and the
// handler is never invoked.
func TestContextRequestBodyMiddleware_OversizedBodyRejected(t *testing.T) {
	const size = 8 << 20 // 8 MiB, far above the 1 MiB default
	bigData := strings.Repeat("x", size)
	body := `{"data":` + `"` + bigData + `"}`

	called := false
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		called = true
		got := webvalidation.RequestBodyFromContext[probeBody](req.Context())
		_ = got
		w.WriteHeader(http.StatusOK)
	})

	mw := webvalidation.NewContextRequestBodyMiddleware[probeBody](nil)(h)
	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	assert.False(t, called, "handler must not run for an oversized body")
	assert.GreaterOrEqual(t, rec.Code, 400, "oversized body should be rejected with 4xx")
	assert.Less(t, rec.Code, 500, "oversized body should be a client error")
}

// TestContextRequestBodyMiddleware_BodyUnderLimitAccepted verifies that a
// normal body under the limit still decodes into the context.
func TestContextRequestBodyMiddleware_BodyUnderLimitAccepted(t *testing.T) {
	var gotLen int
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got := webvalidation.RequestBodyFromContext[probeBody](req.Context())
		gotLen = len(got.Data)
		w.WriteHeader(http.StatusOK)
	})

	mw := webvalidation.NewContextRequestBodyMiddleware[probeBody](nil)(h)
	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader(`{"data":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 5, gotLen)
}

// TestContextRequestBodyMiddleware_CustomLimitRespected verifies a custom
// MaxBodyBytes setting.
func TestContextRequestBodyMiddleware_CustomLimitRespected(t *testing.T) {
	body := `{"data":"` + strings.Repeat("x", 2048) + `"}`

	called := false
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	mw := webvalidation.NewContextRequestBodyMiddleware[probeBody](&webvalidation.ContextRequestBodyMiddlewareOptions{
		MaxBodyBytes: 1024, // 1 KiB
	})(h)
	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	assert.False(t, called, "handler must not run when body exceeds the custom limit")
	assert.GreaterOrEqual(t, rec.Code, 400)
}

// TestContextRequestBodyMiddleware_MalformedBodyRejected documents that a
// malformed JSON body is rejected with 4xx and the handler is not invoked.
func TestContextRequestBodyMiddleware_MalformedBodyRejected(t *testing.T) {
	called := false
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		called = true
	})

	mw := webvalidation.NewContextRequestBodyMiddleware[probeBody](nil)(h)
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("{not json"))
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	assert.False(t, called, "downstream not invoked on malformed body")
	assert.GreaterOrEqual(t, rec.Code, 400)
}
