package logging

import (
	"context"
	"net/http"
	"time"

	aulogging "github.com/StephanHCB/go-autumn-logging"
)

// RequestLoggerTransport //

type RequestLoggerTransportOptions struct {
	// WarningStatusCodeThreshold defines the status code boundary above which
	// responses are logged as warnings instead of info. Defaults to 500 (5xx errors).
	WarningStatusCodeThreshold int
}

var _ http.RoundTripper = (*RequestLoggerTransport)(nil)

type RequestLoggerTransport struct {
	base http.RoundTripper
	opts *RequestLoggerTransportOptions
}

func DefaultRequestLoggerTransportOptions() *RequestLoggerTransportOptions {
	return &RequestLoggerTransportOptions{
		WarningStatusCodeThreshold: defaultWarningStatusCodeThreshold,
	}
}

// withRequestLoggerTransportDefaults returns an options struct that is never
// nil and whose zero-valued fields are filled with the defaults, so a
// caller-supplied zero-value struct cannot silently disable warning-level
// logging (a zero threshold would log every request as a warning).
func withRequestLoggerTransportDefaults(opts *RequestLoggerTransportOptions) *RequestLoggerTransportOptions {
	defaults := DefaultRequestLoggerTransportOptions()
	if opts == nil {
		return defaults
	}
	effective := *opts
	if effective.WarningStatusCodeThreshold <= 0 {
		effective.WarningStatusCodeThreshold = defaults.WarningStatusCodeThreshold
	}
	return &effective
}

func NewRequestLoggerTransport(rt http.RoundTripper, opts *RequestLoggerTransportOptions) *RequestLoggerTransport {
	if rt == nil {
		rt = http.DefaultTransport
	}
	opts = withRequestLoggerTransportDefaults(opts)

	return &RequestLoggerTransport{
		base: rt,
		opts: opts,
	}
}

func (t *RequestLoggerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	startTime := time.Now()
	res, err := t.base.RoundTrip(req)
	statusCode := 0
	if res != nil {
		statusCode = res.StatusCode
	}

	t.logResponse(req.Context(), req.Method, req.URL.String(), statusCode, err, startTime)
	return res, err
}

func (t *RequestLoggerTransport) logResponse(
	ctx context.Context,
	method string,
	requestURL string,
	responseStatusCode int,
	err error,
	startTime time.Time,
) {
	reqDuration := time.Since(startTime).Milliseconds()
	if err != nil || responseStatusCode >= t.opts.WarningStatusCodeThreshold {
		aulogging.Logger.Ctx(ctx).
			Warn().
			WithErr(err).
			Printf("request %s %s -> %d (%d ms)", method, requestURL, responseStatusCode, reqDuration)
		return
	}
	aulogging.Logger.Ctx(ctx).
		Info().
		Printf("request %s %s -> %d (%d ms)", method, requestURL, responseStatusCode, reqDuration)
}
