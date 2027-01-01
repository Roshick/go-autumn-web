package auth_test

// Tests for the authorization-failure audit logging in
// NewAuthorizationMiddleware. Uses the same capturing-fake-logger scaffolding
// as logging/requestlog_probe_test.go (the fakes cannot be shared across
// packages, so the minimal versions live here).

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	aulogging "github.com/StephanHCB/go-autumn-logging"
	auloggingapi "github.com/StephanHCB/go-autumn-logging/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	auth "github.com/Roshick/go-autumn-web/auth"
)

// ---- capturing fake logger -------------------------------------------------

type logEntry struct {
	level  string
	fields map[string]string
	msg    string
}

type fakeLeveled struct {
	entries *[]logEntry
	level   string
	fields  map[string]string
}

func (l fakeLeveled) WithErr(_ error) auloggingapi.LeveledLoggingImplementation { return l }
func (l fakeLeveled) With(key string, value string) auloggingapi.LeveledLoggingImplementation {
	m := make(map[string]string, len(l.fields)+1)
	maps.Copy(m, l.fields)
	m[key] = value
	return fakeLeveled{entries: l.entries, level: l.level, fields: m}
}
func (l fakeLeveled) Print(v ...any) {
	*l.entries = append(*l.entries, logEntry{level: l.level, fields: l.fields, msg: fmt.Sprint(v...)})
}
func (l fakeLeveled) Printf(format string, v ...any) {
	*l.entries = append(*l.entries, logEntry{level: l.level, fields: l.fields, msg: fmt.Sprintf(format, v...)})
}

type fakeAware struct {
	entries *[]logEntry
}

func (f fakeAware) Trace() auloggingapi.LeveledLoggingImplementation {
	return fakeLeveled{entries: f.entries, level: "trace", fields: map[string]string{}}
}
func (f fakeAware) Debug() auloggingapi.LeveledLoggingImplementation {
	return fakeLeveled{entries: f.entries, level: "debug", fields: map[string]string{}}
}
func (f fakeAware) Info() auloggingapi.LeveledLoggingImplementation {
	return fakeLeveled{entries: f.entries, level: "info", fields: map[string]string{}}
}
func (f fakeAware) Warn() auloggingapi.LeveledLoggingImplementation {
	return fakeLeveled{entries: f.entries, level: "warn", fields: map[string]string{}}
}
func (f fakeAware) Error() auloggingapi.LeveledLoggingImplementation {
	return fakeLeveled{entries: f.entries, level: "error", fields: map[string]string{}}
}
func (f fakeAware) Fatal() auloggingapi.LeveledLoggingImplementation {
	return fakeLeveled{entries: f.entries, level: "fatal", fields: map[string]string{}}
}
func (f fakeAware) Panic() auloggingapi.LeveledLoggingImplementation {
	return fakeLeveled{entries: f.entries, level: "panic", fields: map[string]string{}}
}

type fakeLogging struct {
	entries *[]logEntry
}

func (f fakeLogging) Ctx(_ context.Context) auloggingapi.ContextAwareLoggingImplementation {
	return fakeAware(f)
}
func (f fakeLogging) NoCtx() auloggingapi.ContextAwareLoggingImplementation {
	return fakeAware(f)
}

func useFakeLogger(t *testing.T) *[]logEntry {
	t.Helper()
	entries := new([]logEntry)
	original := aulogging.Logger
	//nolint:reassign // swapping the package logger is the documented way to capture log output
	aulogging.Logger = &fakeLogging{entries: entries}
	t.Cleanup(restoreLogger(original))
	return entries
}

// restoreLogger returns a cleanup function that puts the given logger back as
// the package-level logging implementation.
func restoreLogger(logger auloggingapi.LoggingImplementation) func() {
	return func() {
		//nolint:reassign // the previous logger has to be restored after the test finished
		aulogging.Logger = logger
	}
}

// ---- tests -----------------------------------------------------------------

var (
	errFirst  = errors.New("first rejected")
	errSecond = errors.New("second rejected")
)

//
//nolint:paralleltest // must stay sequential: it swaps the global aulogging.Logger while parallel tests in this package log foreign entries into it
func TestAuthorizationMiddleware_LogsFailureOnRejectedRequest(t *testing.T) {
	entries := useFakeLogger(t)

	handlerCalled := false
	mw := auth.NewAuthorizationMiddleware(nil)(http.HandlerFunc(
		func(_ http.ResponseWriter, _ *http.Request) { handlerCalled = true },
	))

	req := httptest.NewRequest(http.MethodGet, "/secret", nil)
	req.Header.Set("User-Agent", "probe-agent")
	w := httptest.NewRecorder()
	mw.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.False(t, handlerCalled)

	require.Len(t, *entries, 1, "exactly one audit log entry expected")
	assert.Equal(t, "warn", (*entries)[0].level)
	assert.Equal(t, "authorization failed", (*entries)[0].msg)
	assert.Equal(t, http.MethodGet, (*entries)[0].fields["request-method"])
	assert.Equal(t, "/secret", (*entries)[0].fields["url-path"])
	assert.Equal(t, "probe-agent", (*entries)[0].fields["user-agent"])
	assert.Contains(t, (*entries)[0].fields["reason"], "all authentication methods rejected",
		"audit entry must carry the rejection reason")
}

//
//nolint:paralleltest // must stay sequential: it swaps the global aulogging.Logger while parallel tests in this package log foreign entries into it
func TestAuthorizationMiddleware_NoLogOnSuccessfulRequest(t *testing.T) {
	entries := useFakeLogger(t)

	mw := auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
		Authenticators: []auth.Authenticator{
			func(_ *http.Request) (*auth.Principal, error) {
				return &auth.Principal{Subject: "ok"}, nil
			},
		},
	})(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	mw.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	assert.Empty(t, *entries, "successful requests must not produce audit log entries")
}

//
//nolint:paralleltest // must stay sequential: it swaps the global aulogging.Logger while parallel tests in this package log foreign entries into it
func TestAuthorizationMiddleware_LogsOncePerRejectedRequest(t *testing.T) {
	entries := useFakeLogger(t)

	mw := auth.NewAuthorizationMiddleware(&auth.AuthorizationMiddlewareOptions{
		Authenticators: []auth.Authenticator{
			func(_ *http.Request) (*auth.Principal, error) { return nil, errFirst },
			func(_ *http.Request) (*auth.Principal, error) { return nil, errSecond },
		},
	})(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	mw.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/a", nil))
	mw.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/b", nil))

	require.Len(t, *entries, 2, "one audit entry per rejected request, not per failed Authenticator")
	assert.Equal(t, "warn", (*entries)[0].level)
	assert.Equal(t, "/a", (*entries)[0].fields["url-path"])
	assert.Equal(t, "/b", (*entries)[1].fields["url-path"])
	assert.Contains(t, (*entries)[0].fields["reason"], "first rejected")
	assert.Contains(t, (*entries)[0].fields["reason"], "second rejected",
		"audit entry must join all rejection reasons")
}
