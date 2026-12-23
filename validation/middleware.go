package validation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/render"

	weberrors "github.com/Roshick/go-autumn-web/errors"
)

// ContextRequestBodyMiddleware //

type ContextRequestBodyMiddlewareOptions struct {
	ErrorResponse render.Renderer
	// MaxBodyBytes limits the size of the request body that is read and
	// decoded. Requests with a larger body are rejected. Zero or negative
	// values fall back to the default (1 MiB).
	MaxBodyBytes int64
}

func DefaultContextRequestBodyMiddlewareOptions() *ContextRequestBodyMiddlewareOptions {
	return &ContextRequestBodyMiddlewareOptions{
		ErrorResponse: weberrors.NewInvalidRequestBodyResponse(),
		MaxBodyBytes:  DefaultMaxBodyBytes,
	}
}

// DefaultMaxBodyBytes is the default request body size limit (1 MiB) applied
// by ContextRequestBodyMiddleware.
const DefaultMaxBodyBytes int64 = 1 << 20

// withContextRequestBodyMiddlewareDefaults returns an options struct that is
// never nil and whose zero-valued fields are filled with the defaults, so a
// caller-supplied zero-value struct cannot silently disable the body size
// limit or panic on a nil error response.
func withContextRequestBodyMiddlewareDefaults(
	opts *ContextRequestBodyMiddlewareOptions,
) *ContextRequestBodyMiddlewareOptions {
	defaults := DefaultContextRequestBodyMiddlewareOptions()
	if opts == nil {
		return defaults
	}
	effective := *opts
	if effective.ErrorResponse == nil {
		effective.ErrorResponse = defaults.ErrorResponse
	}
	if effective.MaxBodyBytes <= 0 {
		effective.MaxBodyBytes = defaults.MaxBodyBytes
	}
	return &effective
}

func NewContextRequestBodyMiddleware[B any](
	opts *ContextRequestBodyMiddlewareOptions,
) func(next http.Handler) http.Handler {
	opts = withContextRequestBodyMiddlewareDefaults(opts)

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			req.Body = http.MaxBytesReader(w, req.Body, opts.MaxBodyBytes)
			body := new(B)
			decoder := json.NewDecoder(req.Body)
			err := decoder.Decode(body)
			if err == nil {
				var trailing json.RawMessage
				if err = decoder.Decode(&trailing); errors.Is(err, io.EOF) {
					err = nil
				} else if err == nil {
					err = errors.New("request body must contain exactly one JSON value")
				}
			}
			if err != nil {
				if err = render.Render(w, req, opts.ErrorResponse); err != nil {
					panic(err)
				}
				return
			}
			ctx := context.WithValue(req.Context(), requestBodyContextKey[B]{}, *body)
			next.ServeHTTP(w, req.WithContext(ctx))
		}
		return http.HandlerFunc(fn)
	}
}

// RequiredHeaderMiddleware //

type RequiredHeaderMiddlewareOptions struct {
	ErrorResponse render.Renderer
}

func DefaultRequiredHeaderMiddlewareOptions() *RequiredHeaderMiddlewareOptions {
	return &RequiredHeaderMiddlewareOptions{
		ErrorResponse: weberrors.NewMissingRequiredHeaderResponse(),
	}
}

func NewRequiredHeaderMiddleware(
	headerName string,
	opts *RequiredHeaderMiddlewareOptions,
) func(next http.Handler) http.Handler {
	if opts == nil {
		opts = DefaultRequiredHeaderMiddlewareOptions()
	}

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			if req.Header.Get(headerName) == "" {
				if err := render.Render(w, req, opts.ErrorResponse); err != nil {
					panic(err)
				}
				return
			}
			next.ServeHTTP(w, req)
		}
		return http.HandlerFunc(fn)
	}
}
