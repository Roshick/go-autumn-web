package resiliency

import (
	"net/http"
	"time"

	"github.com/sony/gobreaker/v2"
)

const (
	defaultCircuitBreakerName        = "default"
	defaultCircuitBreakerMaxRequests = 5
	defaultCircuitBreakerInterval    = 60 * time.Second
	defaultCircuitBreakerTimeout     = 60 * time.Second
	defaultCircuitBreakerMinRequests = 5
)

const defaultCircuitBreakerFailureRatio = 0.6

type CircuitBreakerTransportOptions struct {
	gobreaker.Settings
}

var _ http.RoundTripper = (*CircuitBreakerTransport)(nil)

type CircuitBreakerTransport struct {
	base http.RoundTripper
	cb   *gobreaker.CircuitBreaker[*http.Response]
}

func DefaultCircuitBreakerTransportOptions() *CircuitBreakerTransportOptions {
	return &CircuitBreakerTransportOptions{
		Settings: gobreaker.Settings{
			Name:        defaultCircuitBreakerName,
			MaxRequests: defaultCircuitBreakerMaxRequests,
			Interval:    defaultCircuitBreakerInterval,
			Timeout:     defaultCircuitBreakerTimeout,
			ReadyToTrip: func(counts gobreaker.Counts) bool {
				failureRatio := float64(counts.TotalFailures) / float64(counts.Requests)
				return counts.Requests >= defaultCircuitBreakerMinRequests &&
					failureRatio >= defaultCircuitBreakerFailureRatio
			},
		},
	}
}

func NewCircuitBreakerTransport(rt http.RoundTripper, opts *CircuitBreakerTransportOptions) *CircuitBreakerTransport {
	if rt == nil {
		rt = http.DefaultTransport
	}
	if opts == nil {
		opts = DefaultCircuitBreakerTransportOptions()
	}

	//nolint:bodyclose // gobreaker.Execute owns the response lifecycle and hands the response to the caller.
	cb := gobreaker.NewCircuitBreaker[*http.Response](opts.Settings)
	return &CircuitBreakerTransport{
		base: rt,
		cb:   cb,
	}
}

func (t *CircuitBreakerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.cb.Execute(func() (*http.Response, error) {
		return t.base.RoundTrip(req)
	})
}
