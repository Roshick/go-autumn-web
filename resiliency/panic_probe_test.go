package resiliency_test

// REGRESSION TEST: PanicRecoveryMiddleware must log the recovered panic
// value (not just the stack trace) so the root cause of recovered panics is
// present in the logs.
//
// Uses the same capturing-fake-logger technique as logging/requestlog_probe_test.go.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	aulogging "github.com/StephanHCB/go-autumn-logging"
	auloggingapi "github.com/StephanHCB/go-autumn-logging/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	webresiliency "github.com/Roshick/go-autumn-web/resiliency"
)

// restoreLogger returns a cleanup function that puts the given logger back as
// the package-level logging implementation.
func restoreLogger(logger auloggingapi.LoggingImplementation) func() {
	return func() {
		//nolint:reassign // the previous logger has to be restored after the test finished
		aulogging.Logger = logger
	}
}

const panicMessage = "unique_violation on table invoices for tenant acme"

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

type fakeAware struct{ entries *[]logEntry }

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

type fakeLogging struct{ entries *[]logEntry }

func (f fakeLogging) Ctx(_ context.Context) auloggingapi.ContextAwareLoggingImplementation {
	return fakeAware(f)
}
func (f fakeLogging) NoCtx() auloggingapi.ContextAwareLoggingImplementation {
	return fakeAware(f)
}

// TestPanicRecoveryMiddleware_LogsPanicValue: handler panics with a
// distinctive error value; the captured log entry must contain both the stack
// trace and the panic value.
//
//nolint:paralleltest // must stay sequential: it swaps the global aulogging.Logger and the parallel subtests of TestNewPanicRecoveryMiddleware panic into whatever logger is installed
func TestPanicRecoveryMiddleware_LogsPanicValue(t *testing.T) {
	entries := new([]logEntry)
	original := aulogging.Logger
	//nolint:reassign // swapping the package logger is the documented way to capture log output
	aulogging.Logger = &fakeLogging{entries: entries}
	t.Cleanup(restoreLogger(original))

	explodingHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic(errors.New(panicMessage))
	})

	mw := webresiliency.NewPanicRecoveryMiddleware(nil)(explodingHandler)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/invoices", nil))

	// only consider entries this middleware produced for our distinctive panic value
	mine := slices.DeleteFunc(*entries, func(e logEntry) bool {
		return e.fields["panic-value"] != panicMessage
	})

	require.Len(t, mine, 1, "exactly one error log entry expected")

	captured := mine[0]
	assert.Equal(t, "error", captured.level)

	// stack trace IS present...
	assert.Contains(t, captured.fields["stack-trace"], "goroutine", "stack trace should be logged")

	// ...and the actual panic value must also be present in the log entry:
	all := captured.msg + fmt.Sprint(captured.fields)
	assert.Contains(t, all, panicMessage,
		"recovered panic value must be logged so the root cause is not lost")
	assert.Equal(t, panicMessage, captured.fields["panic-value"])

	assert.Equal(t, "recovered from panic", captured.msg)
}
