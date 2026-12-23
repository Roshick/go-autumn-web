package validation_test

// REGRESSION TEST: ContextRequestBodyMiddleware must enforce a request body
// size limit. Oversized bodies are rejected instead of being fully decoded
// (previously there was no limit at all — a multi-megabyte payload was read,
// decoded, and placed into the request context).

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	webvalidation "github.com/Roshick/go-autumn-web/validation"
)

type probeBody struct {
	Data string `json:"data"`
}

// TestContextRequestBodyMiddleware_OversizedBodyRejected verifies that a body
// larger than the default limit (1 MiB) is rejected with a 4xx error and the
// handler is never invoked.
func TestContextRequestBodyMiddleware_OversizedBodyRejected(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	body := `{"data":"` + strings.Repeat("x", 2048) + `"}`

	called := false
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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
	t.Parallel()
	called := false
	h := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})

	mw := webvalidation.NewContextRequestBodyMiddleware[probeBody](nil)(h)
	req := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader("{not json"))
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	assert.False(t, called, "downstream not invoked on malformed body")
	assert.GreaterOrEqual(t, rec.Code, 400)
}

func TestContextRequestBodyMiddleware_RejectsTrailingData(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"second JSON value": `{"data":"first"} {"data":"second"}`,
		"trailing junk":     `{"data":"first"} garbage`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			called := false
			h := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
				called = true
			})

			mw := webvalidation.NewContextRequestBodyMiddleware[probeBody](nil)(h)
			req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(body))
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			assert.False(t, called, "downstream must not run when data follows the JSON value")
			assert.GreaterOrEqual(t, rec.Code, 400)
			assert.Less(t, rec.Code, 500)
		})
	}
}

func TestContextRequestBodyMiddleware_AcceptsWhitespaceAtExactLimit(t *testing.T) {
	t.Parallel()
	body := `{"data":"x"}`
	const limit = 16
	body += strings.Repeat(" ", limit-len(body))
	var got string
	h := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got = webvalidation.RequestBodyFromContext[probeBody](req.Context()).Data
		w.WriteHeader(http.StatusOK)
	})

	mw := webvalidation.NewContextRequestBodyMiddleware[probeBody](&webvalidation.ContextRequestBodyMiddlewareOptions{
		MaxBodyBytes: limit,
	})(h)
	req := httptest.NewRequest(http.MethodPost, "/body", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "x", got)
}

func TestContextRequestBodyMiddleware_RejectsOversizedTrailingWhitespaceFromStream(t *testing.T) {
	t.Parallel()
	reader, writer := io.Pipe()
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		defer writer.Close()
		if _, err := io.WriteString(writer, `{"data":"x"}`); err != nil {
			return
		}
		for range 8 {
			if _, err := io.WriteString(writer, strings.Repeat(" ", 8)); err != nil {
				return
			}
		}
	}()

	called := false
	h := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		called = true
	})
	mw := webvalidation.NewContextRequestBodyMiddleware[probeBody](&webvalidation.ContextRequestBodyMiddlewareOptions{
		MaxBodyBytes: 16,
	})(h)
	req := httptest.NewRequest(http.MethodPost, "/body", reader)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)
	_ = req.Body.Close()
	<-writerDone

	assert.False(t, called, "downstream must not run when trailing whitespace exceeds the limit")
	assert.GreaterOrEqual(t, rec.Code, 400)
	assert.Less(t, rec.Code, 500)
}
