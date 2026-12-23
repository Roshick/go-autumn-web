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

// defaultCORSMaxAge seconds is the preflight cache duration: one hour.
const defaultCORSMaxAge = 3600

func DefaultCORSMiddlewareOptions() *CORSMiddlewareOptions {
	return &CORSMiddlewareOptions{
		AllowOrigin:             "*",
		AllowCredentials:        false, // SECURITY FIX: Cannot be true with wildcard origin
		MaxAge:                  defaultCORSMaxAge,
		AdditionalAllowHeaders:  []string{},
		AdditionalExposeHeaders: []string{},
	}
}

// allowedPreflightHeaders builds the normalized, lower-cased set of headers a
// preflight may request.
func allowedPreflightHeaders(opts *CORSMiddlewareOptions) map[string]struct{} {
	allowed := map[string]struct{}{
		strings.ToLower(header.Accept):      {},
		strings.ToLower(header.ContentType): {},
	}
	for _, h := range opts.AdditionalAllowHeaders {
		allowed[strings.ToLower(strings.TrimSpace(h))] = struct{}{}
	}
	return allowed
}

// writeCORSHeaders sets the shared CORS response headers.
func writeCORSHeaders(w http.ResponseWriter, opts *CORSMiddlewareOptions) {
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
}

// isPreflight reports whether the request is a real CORS preflight, i.e. an
// OPTIONS request carrying the Access-Control-Request-Method header. Plain
// OPTIONS requests (e.g. RPC-style probes) are not preflights.
func isPreflight(req *http.Request) bool {
	return req.Method == http.MethodOptions && req.Header.Get(header.AccessControlRequestMethod) != ""
}

// disallowedPreflightHeader returns the first header named in the
// Access-Control-Request-Headers field that is not on the allow list, or an
// empty string when every requested header is allowed. Browsers enforce this
// anyway, but rejecting early gives a clear signal and avoids advertising a
// preflight cache entry for a request that can never succeed.
func disallowedPreflightHeader(req *http.Request, allowed map[string]struct{}) string {
	requested := req.Header.Get(header.AccessControlRequestHeaders)
	for h := range strings.SplitSeq(requested, ",") {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		if _, ok := allowed[h]; !ok {
			return h
		}
	}
	return ""
}

// writePreflightCacheControl advertises how long the preflight may be cached.
func writePreflightCacheControl(w http.ResponseWriter, opts *CORSMiddlewareOptions) {
	// Preflight cache control only applies to real preflights.
	if opts.MaxAge > 0 {
		w.Header().Set(header.AccessControlMaxAge, strconv.Itoa(opts.MaxAge))
	}
}

func NewCORSMiddleware(opts *CORSMiddlewareOptions) func(next http.Handler) http.Handler {
	if opts == nil {
		opts = DefaultCORSMiddlewareOptions()
	}

	if opts.AllowOrigin == "*" && opts.AllowCredentials {
		opts.AllowCredentials = false
	}

	allowedRequestHeaders := allowedPreflightHeaders(opts)

	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, req *http.Request) {
			writeCORSHeaders(w, opts)

			if isPreflight(req) {
				if offender := disallowedPreflightHeader(req, allowedRequestHeaders); offender != "" {
					http.Error(
						w,
						"requested header not allowed by CORS policy: "+offender,
						http.StatusForbidden,
					)
					return
				}

				writePreflightCacheControl(w, opts)
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, req)
		}
		return http.HandlerFunc(fn)
	}
}
