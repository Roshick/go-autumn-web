package resiliency

import (
	"fmt"
	"net/http"
	"runtime/debug"

	weberrors "github.com/Roshick/go-autumn-web/errors"
	"github.com/Roshick/go-autumn-web/logging"
	aulogging "github.com/StephanHCB/go-autumn-logging"
	"github.com/go-chi/render"
)

// PanicRecoveryMiddleware //

type PanicRecoveryMiddlewareOptions struct {
	ErrorResponse render.Renderer
}

func DefaultPanicRecoveryMiddlewareOptions() *PanicRecoveryMiddlewareOptions {
	return &PanicRecoveryMiddlewareOptions{
		ErrorResponse: weberrors.NewPanicRecoveryResponse(),
	}
}

func NewPanicRecoveryMiddleware(opts *PanicRecoveryMiddlewareOptions) func(next http.Handler) http.Handler {
	if opts == nil {
		opts = DefaultPanicRecoveryMiddlewareOptions()
	} else if opts.ErrorResponse == nil {
		effective := *opts
		effective.ErrorResponse = DefaultPanicRecoveryMiddlewareOptions().ErrorResponse
		opts = &effective
	}

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			defer func() {
				ctx := req.Context()
				rvr := recover()
				if rvr == http.ErrAbortHandler {
					panic(rvr)
				}
				if rvr != nil {
					leveled := aulogging.Logger.Ctx(ctx).Error().
						With(logging.LogFieldStackTrace, string(debug.Stack())).
						With(logging.LogFieldPanicValue, fmt.Sprintf("%v", rvr))
					if err, isErr := rvr.(error); isErr {
						leveled = leveled.WithErr(err)
					}
					leveled.Print("recovered from panic")
					if err := render.Render(w, req, opts.ErrorResponse); err != nil {
						panic(err)
					}
				}
			}()

			next.ServeHTTP(w, req)
		}
		return http.HandlerFunc(fn)
	}
}
