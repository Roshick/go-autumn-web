package security

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Roshick/go-autumn-web/header"
)

// CORSMiddleware //

type CORSMiddlewareOptions struct {
	AllowOrigin             string
	AllowCredentials        bool
	MaxAge                  int
	AdditionalAllowHeaders  []string
	AdditionalExposeHeaders []string
}

func DefaultCORSMiddlewareOptions() *CORSMiddlewareOptions {
	return &CORSMiddlewareOptions{
		AllowOrigin:             "*",
		AllowCredentials:        false, // SECURITY FIX: Cannot be true with wildcard origin
		MaxAge:                  3600,  // Cache preflight for 1 hour
		AdditionalAllowHeaders:  []string{},
		AdditionalExposeHeaders: []string{},
	}
}

func NewCORSMiddleware(opts *CORSMiddlewareOptions) func(next http.Handler) http.Handler {
	if opts == nil {
		opts = DefaultCORSMiddlewareOptions()
	}

	if opts.AllowOrigin == "*" && opts.AllowCredentials {
		opts.AllowCredentials = false
	}

	// Normalized, lower-cased set of headers a preflight may request.
	allowedRequestHeaders := map[string]struct{}{
		strings.ToLower(header.Accept):      {},
		strings.ToLower(header.ContentType): {},
	}
	for _, h := range opts.AdditionalAllowHeaders {
		allowedRequestHeaders[strings.ToLower(strings.TrimSpace(h))] = struct{}{}
	}

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			// Responses differ per Origin whenever the allowed origin is not
			// a constant wildcard, so caches must key on it.
			if opts.AllowOrigin != "*" {
				w.Header().Add(header.Vary, "Origin")
			}

			w.Header().Set(header.AccessControlAllowOrigin, opts.AllowOrigin)

			w.Header().Set(header.AccessControlAllowMethods, strings.Join([]string{
				http.MethodGet,
				http.MethodHead,
				http.MethodPost,
				http.MethodPut,
				http.MethodPatch,
				http.MethodDelete,
			}, ", "))

			w.Header().Set(header.AccessControlAllowHeaders, strings.Join(append([]string{
				header.Accept,
				header.ContentType,
			}, opts.AdditionalAllowHeaders...), ", "))

			if opts.AllowCredentials && opts.AllowOrigin != "*" {
				w.Header().Set(header.AccessControlAllowCredentials, "true")
			}

			w.Header().Set(header.AccessControlExposeHeaders, strings.Join(append([]string{
				header.CacheControl,
				header.ContentSecurityPolicy,
				header.ContentType,
				header.Location,
			}, opts.AdditionalExposeHeaders...), ", "))

			// Only intercept real CORS preflights: an OPTIONS request that
			// carries the Access-Control-Request-Method header. Plain OPTIONS
			// requests (e.g. RPC-style probes) fall through to the handler.
			if req.Method == http.MethodOptions && req.Header.Get(header.AccessControlRequestMethod) != "" {
				// Validate every requested header against the allow list.
				// Browsers enforce this anyway, but rejecting early gives a
				// clear signal and avoids advertising a preflight cache entry
				// for a request that can never succeed.
				if requested := req.Header.Get(header.AccessControlRequestHeaders); requested != "" {
					for _, h := range strings.Split(requested, ",") {
						h = strings.ToLower(strings.TrimSpace(h))
						if h == "" {
							continue
						}
						if _, ok := allowedRequestHeaders[h]; !ok {
							http.Error(w, "requested header not allowed by CORS policy: "+strings.TrimSpace(h), http.StatusForbidden)
							return
						}
					}
				}

				// Preflight cache control only applies to real preflights.
				if opts.MaxAge > 0 {
					w.Header().Set(header.AccessControlMaxAge, strconv.Itoa(opts.MaxAge))
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, req)
		}
		return http.HandlerFunc(fn)
	}
}
