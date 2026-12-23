package resiliency

import (
	"errors"
	"fmt"
	"net/http"
	"runtime/debug"

	aulogging "github.com/StephanHCB/go-autumn-logging"
	"github.com/go-chi/render"

	weberrors "github.com/Roshick/go-autumn-web/errors"
	"github.com/Roshick/go-autumn-web/logging"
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
				logAndRenderPanic(w, req, recover(), opts.ErrorResponse)
			}()

			next.ServeHTTP(w, req)
		}
		return http.HandlerFunc(fn)
	}
}

// logAndRenderPanic reports a recovered value and renders the configured error
// response. A recovered [http.ErrAbortHandler] is never swallowed: it is
// re-panicked so that net/http can abort the connection quietly.
func logAndRenderPanic(w http.ResponseWriter, req *http.Request, rvr any, errResponse render.Renderer) {
	if abortErr, isAbort := rvr.(error); isAbort && errors.Is(abortErr, http.ErrAbortHandler) {
		panic(rvr)
	}
	if rvr == nil {
		return
	}

	leveled := aulogging.Logger.Ctx(req.Context()).Error().
		With(logging.LogFieldStackTrace, string(debug.Stack())).
		With(logging.LogFieldPanicValue, fmt.Sprintf("%v", rvr))
	if err, isErr := rvr.(error); isErr {
		leveled = leveled.WithErr(err)
	}
	leveled.Print("recovered from panic")

	if err := render.Render(w, req, errResponse); err != nil {
		panic(err)
	}
}
