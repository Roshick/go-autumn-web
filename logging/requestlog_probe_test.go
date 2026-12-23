package logging_test

// PROBE TESTS (temporary): demonstrate that NewRequestLoggerMiddleware with
// a custom (non-default) options struct skips per-field defaulting, so
// WarningStatusCodeThreshold == 0 makes every request log as Warn.
//
// These tests swap the aulogging.Logger package variable for a capturing
// fake and inject a *slog.Logger into the request context (the middleware
// only logs when a logger is present in ctx).

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	sloglogging "github.com/Roshick/go-autumn-slog"
	aulogging "github.com/StephanHCB/go-autumn-logging"
	auloggingapi "github.com/StephanHCB/go-autumn-logging/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	weblogging "github.com/Roshick/go-autumn-web/logging"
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

// useFakeLogger swaps in a capturing logger and returns the captured entries.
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

func requestWithSlogLogger(path string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r = r.WithContext(sloglogging.ContextWithLogger(r.Context(), slog.Default()))
	return r
}

// ---- probes -----------------------------------------------------------------

// TestRequestLoggerMiddleware_ZeroValueOptsBehavesLikeDefaults is a
// regression test: a caller that supplies &RequestLoggerMiddlewareOptions{}
// (a perfectly reasonable thing to do — the zero value) used to get
// WarningStatusCodeThreshold=0, so even a 200 response was logged at WARN
// level. Per-field defaulting now makes the zero value behave like the
// defaults (threshold 500).
//
//nolint:paralleltest // must stay sequential: it swaps the global aulogging.Logger while parallel tests in this package log foreign entries into it
func TestRequestLoggerMiddleware_ZeroValueOptsBehavesLikeDefaults(t *testing.T) {
	entries := useFakeLogger(t)

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	mw := weblogging.NewRequestLoggerMiddleware(&weblogging.RequestLoggerMiddlewareOptions{})(okHandler)
	mw.ServeHTTP(httptest.NewRecorder(), requestWithSlogLogger("/healthy"))

	require.Len(t, *entries, 1, "exactly one log entry expected")
	t.Logf("custom opts entry: level=%q msg=%q", (*entries)[0].level, (*entries)[0].msg)
	// FIXED: the zero-value opts get the default threshold of 500 applied,
	// so a 200 response is logged at INFO level.
	assert.Equal(t, "info", (*entries)[0].level,
		"zero-value opts should behave like the defaults: 200 logged as info")
}

// TestRequestLoggerMiddleware_DefaultOptsLogsInfo is the control: the default
// options struct applies the 500 threshold, so 200 responses log at INFO.
//
//nolint:paralleltest // must stay sequential: it swaps the global aulogging.Logger while parallel tests in this package log foreign entries into it
func TestRequestLoggerMiddleware_DefaultOptsLogsInfo(t *testing.T) {
	entries := useFakeLogger(t)

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	mw := weblogging.NewRequestLoggerMiddleware(nil)(okHandler) // nil -> defaults
	mw.ServeHTTP(httptest.NewRecorder(), requestWithSlogLogger("/healthy"))

	require.Len(t, *entries, 1)
	assert.Equal(t, "info", (*entries)[0].level)
}
