package tracing

import (
	"crypto/rand"
	"fmt"
	"net/http"

	slogging "github.com/Roshick/go-autumn-slog"
	"go.opentelemetry.io/otel/trace"

	"github.com/Roshick/go-autumn-web/header"
	"github.com/Roshick/go-autumn-web/logging"
)

// TracingLoggerMiddleware //

type LoggerMiddlewareOptions struct {
	LogFieldTraceID string
	LogFieldSpanID  string
}

func DefaultTracingLoggerMiddlewareOptions() *LoggerMiddlewareOptions {
	return &LoggerMiddlewareOptions{
		LogFieldTraceID: logging.LogFieldTraceID,
		LogFieldSpanID:  logging.LogFieldSpanID,
	}
}

func NewTracingLoggerMiddleware(opts *LoggerMiddlewareOptions) func(next http.Handler) http.Handler {
	if opts == nil {
		opts = DefaultTracingLoggerMiddlewareOptions()
	}

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()

			if logger := slogging.FromContext(ctx); logger != nil {
				spanCtx := trace.SpanContextFromContext(ctx)
				if spanCtx.HasTraceID() {
					logger = logger.With(opts.LogFieldTraceID, spanCtx.TraceID().String())
				}
				if spanCtx.HasSpanID() {
					logger = logger.With(opts.LogFieldSpanID, spanCtx.SpanID().String())
				}
				ctx = slogging.ContextWithLogger(ctx, logger)
			}

			next.ServeHTTP(w, req.WithContext(ctx))
		}
		return http.HandlerFunc(fn)
	}
}

// RequestIDHeaderMiddleware //

type RequestIDHeaderMiddlewareOptions struct {
	HeaderName  string
	GeneratorFn func() string
}

func DefaultRequestIDHeaderMiddlewareOptions() *RequestIDHeaderMiddlewareOptions {
	return &RequestIDHeaderMiddlewareOptions{
		HeaderName:  header.XRequestID,
		GeneratorFn: DefaultRequestIDGenerator,
	}
}

func NewRequestIDHeaderMiddleware(opts *RequestIDHeaderMiddlewareOptions) func(next http.Handler) http.Handler {
	if opts == nil {
		opts = DefaultRequestIDHeaderMiddlewareOptions()
	}

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()

			requestID := sanitizeRequestID(req.Header.Get(opts.HeaderName), maxRequestIDLength)
			if requestID == "" {
				requestID = opts.GeneratorFn()
			}
			// If no request ID could be determined (invalid client ID and a
			// generator that failed), no ID is set rather than echoing or
			// guessing one.
			if requestID != "" {
				w.Header().Set(opts.HeaderName, requestID)
				ctx = ContextWithRequestID(ctx, requestID)
			}

			next.ServeHTTP(w, req.WithContext(ctx))
		}
		return http.HandlerFunc(fn)
	}
}

// maxRequestIDLength caps the length of a client-supplied request ID. IDs
// longer than this are rejected and replaced by a generated one.
const maxRequestIDLength = 256

// sanitizeRequestID validates a client-supplied request ID. An ID is only
// accepted when it is within the length limit and consists solely of
// printable ASCII characters. Control characters, non-ASCII characters, and
// oversized IDs are rejected so a malicious client cannot inject log lines or
// oversized headers.
func sanitizeRequestID(id string, maxLength int) string {
	if id == "" || len(id) > maxLength {
		return ""
	}
	for i := range len(id) {
		c := id[i]
		if c < 0x20 || c > 0x7E {
			return ""
		}
	}
	return id
}

// RequestIDLoggerMiddleware //

type RequestIDLoggerMiddlewareOptions struct {
	LogFieldName string
}

func DefaultRequestIDLoggerMiddlewareOptions() RequestIDLoggerMiddlewareOptions {
	return RequestIDLoggerMiddlewareOptions{
		LogFieldName: logging.LogFieldRequestID,
	}
}

func NewRequestIDLoggerMiddleware(opts *RequestIDLoggerMiddlewareOptions) func(next http.Handler) http.Handler {
	if opts == nil {
		opts = &RequestIDLoggerMiddlewareOptions{
			LogFieldName: logging.LogFieldRequestID,
		}
	}

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()

			if logger := slogging.FromContext(ctx); logger != nil {
				requestID := RequestIDFromContext(ctx)
				if requestID != nil && *requestID != "" {
					logger = logger.With(opts.LogFieldName, *requestID)
				}
				ctx = slogging.ContextWithLogger(ctx, logger)
			}

			next.ServeHTTP(w, req.WithContext(ctx))
		}
		return http.HandlerFunc(fn)
	}
}

// DefaultRequestIDGenerator generates a UUID v4 style request ID from
// crypto/rand only.
//
// If the cryptographic random source is unavailable it returns the empty
// string, which the request ID middleware interprets as "no request ID
// could be determined". There is deliberately no timestamp/math-random
// fallback: a predictable request ID is guessable and forgeable, which is
// worse than no correlation ID at all.
// UUID v4 layout constants, see RFC 4122 section 4.1.2 and 4.4.
const (
	uuidLength       = 16
	uuidVersionMask  = 0x0f
	uuidVersionValue = 0x40
	uuidVariantMask  = 0x3f
	uuidVariantValue = 0x80
)

func DefaultRequestIDGenerator() string {
	b := make([]byte, uuidLength)
	if _, err := rand.Read(b); err != nil {
		return ""
	}

	// Set version (4) and variant bits according to RFC 4122
	b[6] = (b[6] & uuidVersionMask) | uuidVersionValue // Version 4
	b[8] = (b[8] & uuidVariantMask) | uuidVariantValue // Variant 10

	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
