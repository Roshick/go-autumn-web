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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	webresiliency "github.com/Roshick/go-autumn-web/resiliency"
	aulogging "github.com/StephanHCB/go-autumn-logging"
	auloggingapi "github.com/StephanHCB/go-autumn-logging/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

func (l fakeLeveled) WithErr(err error) auloggingapi.LeveledLoggingImplementation { return l }
func (l fakeLeveled) With(key string, value string) auloggingapi.LeveledLoggingImplementation {
	m := make(map[string]string, len(l.fields)+1)
	for k, v := range l.fields {
		m[k] = v
	}
	m[key] = value
	return fakeLeveled{entries: l.entries, level: l.level, fields: m}
}
func (l fakeLeveled) Print(v ...interface{}) {
	*l.entries = append(*l.entries, logEntry{level: l.level, fields: l.fields, msg: fmt.Sprint(v...)})
}
func (l fakeLeveled) Printf(format string, v ...interface{}) {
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

func (f fakeLogging) Ctx(ctx context.Context) auloggingapi.ContextAwareLoggingImplementation {
	return fakeAware{entries: f.entries}
}
func (f fakeLogging) NoCtx() auloggingapi.ContextAwareLoggingImplementation {
	return fakeAware{entries: f.entries}
}

// TestPanicRecoveryMiddleware_LogsPanicValue: handler panics with a
// distinctive error value; the captured log entry must contain both the stack
// trace and the panic value.
func TestPanicRecoveryMiddleware_LogsPanicValue(t *testing.T) {
	entries := new([]logEntry)
	original := aulogging.Logger
	aulogging.Logger = &fakeLogging{entries: entries}
	t.Cleanup(func() { aulogging.Logger = original })

	explodingHandler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		panic(errors.New(panicMessage))
	})

	mw := webresiliency.NewPanicRecoveryMiddleware(nil)(explodingHandler)
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/invoices", nil))

	require.Len(t, *entries, 1, "exactly one error log entry expected")

	captured := (*entries)[0]
	assert.Equal(t, "error", captured.level)

	// stack trace IS present...
	assert.Contains(t, captured.fields["stack-trace"], "goroutine", "stack trace should be logged")

	// ...and the actual panic value must also be present in the log entry:
	all := captured.msg + fmt.Sprint(captured.fields)
	assert.Contains(t, all, panicMessage,
		"recovered panic value must be logged so the root cause is not lost")
	assert.Equal(t, panicMessage, captured.fields["panic-value"])

	assert.Equal(t, "recovered from panic", captured.msg)
	assert.True(t, strings.Contains(all, panicMessage),
		"panic value %q should appear in the log entry", panicMessage)
}
