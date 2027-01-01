package logging

import (
	"context"
	"net/http"
	"time"

	logging "github.com/Roshick/go-autumn-slog"
	aulogging "github.com/StephanHCB/go-autumn-logging"
	"github.com/go-chi/chi/v5/middleware"
)

// ContextLoggerMiddleware //

type ContextLoggerMiddlewareOptions struct {
}

func DefaultContextLoggerMiddlewareOptions() *ContextLoggerMiddlewareOptions {
	return &ContextLoggerMiddlewareOptions{}
}

func NewContextLoggerMiddleware(_ *ContextLoggerMiddlewareOptions) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()

			if slogging, ok := aulogging.Logger.(*logging.Logging); ok {
				ctx = logging.ContextWithLogger(ctx, slogging.Logger())
			}

			next.ServeHTTP(w, req.WithContext(ctx))
		}
		return http.HandlerFunc(fn)
	}
}

// ContextCancellationLoggerMiddleware //

type ContextCancellationLoggerMiddlewareOptions struct {
	Description string
}

func DefaultContextCancellationLoggerMiddlewareOptions() *ContextCancellationLoggerMiddlewareOptions {
	return &ContextCancellationLoggerMiddlewareOptions{
		Description: "default",
	}
}

// withContextCancellationLoggerMiddlewareDefaults returns an options struct
// that is never nil and whose zero-valued fields are filled with the
// defaults. This makes a caller-supplied
// &ContextCancellationLoggerMiddlewareOptions{} behave like the default
// instead of logging cancellation messages with an empty context name.
func withContextCancellationLoggerMiddlewareDefaults(
	opts *ContextCancellationLoggerMiddlewareOptions,
) *ContextCancellationLoggerMiddlewareOptions {
	defaults := DefaultContextCancellationLoggerMiddlewareOptions()
	if opts == nil {
		return defaults
	}
	effective := *opts
	if effective.Description == "" {
		effective.Description = defaults.Description
	}
	return &effective
}

func NewContextCancellationLoggerMiddleware(
	opts *ContextCancellationLoggerMiddlewareOptions,
) func(http.Handler) http.Handler {
	opts = withContextCancellationLoggerMiddlewareDefaults(opts)

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			ctx := req.Context()

			if ctx.Err() != nil {
				cause := context.Cause(ctx)
				if cause != nil {
					aulogging.Logger.NoCtx().
						Info().
						WithErr(cause).
						Printf("context '%s' is already canceled", opts.Description)
				}
				return
			}

			next.ServeHTTP(w, req)

			if ctx.Err() != nil {
				cause := context.Cause(ctx)
				if cause != nil {
					aulogging.Logger.NoCtx().
						Info().
						WithErr(cause).
						Printf("context '%s' was canceled during request processing", opts.Description)
				}
			}
		}
		return http.HandlerFunc(fn)
	}
}

// RequestLoggerMiddleware //

// defaultWarningStatusCodeThreshold is the status code boundary above which
// responses are logged as warnings instead of info. 500 means "5xx errors".
const defaultWarningStatusCodeThreshold = 500

type RequestLoggerMiddlewareOptions struct {
	// WarningStatusCodeThreshold defines the status code boundary above which
	// responses are logged as warnings instead of info. Defaults to 500 (5xx errors).
	WarningStatusCodeThreshold int
}

func DefaultRequestLoggerMiddlewareOptions() *RequestLoggerMiddlewareOptions {
	return &RequestLoggerMiddlewareOptions{
		WarningStatusCodeThreshold: defaultWarningStatusCodeThreshold,
	}
}

// withRequestLoggerMiddlewareDefaults returns an options struct that is never
// nil and whose zero-valued fields are filled with the defaults. This makes
// a caller-supplied &RequestLoggerMiddlewareOptions{} behave like the default
// instead of silently misconfiguring the middleware (e.g. a zero
// WarningStatusCodeThreshold would log every response as a warning).
func withRequestLoggerMiddlewareDefaults(opts *RequestLoggerMiddlewareOptions) *RequestLoggerMiddlewareOptions {
	defaults := DefaultRequestLoggerMiddlewareOptions()
	if opts == nil {
		return defaults
	}
	effective := *opts
	if effective.WarningStatusCodeThreshold <= 0 {
		effective.WarningStatusCodeThreshold = defaults.WarningStatusCodeThreshold
	}
	return &effective
}

func NewRequestLoggerMiddleware(opts *RequestLoggerMiddlewareOptions) func(next http.Handler) http.Handler {
	opts = withRequestLoggerMiddlewareDefaults(opts)

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			ww := middleware.NewWrapResponseWriter(w, req.ProtoMajor)
			t1 := time.Now()

			next.ServeHTTP(ww, req)

			ctx := req.Context()
			if logger := logging.FromContext(ctx); logger != nil {
				duration := time.Since(t1).Milliseconds()

				logger = logger.With(
					LogFieldRequestMethod, req.Method,
					LogFieldResponseStatus, ww.Status(),
					LogFieldURLPath, req.URL.Path,
					LogFieldUserAgent, req.UserAgent(),
					LogFieldLogger, "request.incoming",
					LogFieldEventDuration, duration,
				)
				subCtx := logging.ContextWithLogger(ctx, logger)

				if ww.Status() >= opts.WarningStatusCodeThreshold {
					aulogging.Logger.Ctx(subCtx).
						Warn().
						Printf("response %s %s -> %d (%d ms)", req.Method, req.URL.Path, ww.Status(), duration)
					return
				}
				aulogging.Logger.Ctx(subCtx).
					Info().
					Printf("response %s %s -> %d (%d ms)", req.Method, req.URL.Path, ww.Status(), duration)
			}
		}
		return http.HandlerFunc(fn)
	}
}
