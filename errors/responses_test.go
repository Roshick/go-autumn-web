package errors_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/render"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrors "github.com/Roshick/go-autumn-web/errors"
)

func TestErrorResponseConstructors(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name        string
		errResponse apperrors.ErrorResponse
		wantStatus  int
		wantText    string
	}{
		{
			name:        "bad request uses its default message",
			errResponse: apperrors.NewBadRequestResponse("").ErrorResponse,
			wantStatus:  http.StatusBadRequest,
			wantText:    "Bad Request",
		},
		{
			name:        "unauthorized uses its default message",
			errResponse: apperrors.NewUnauthorizedResponse("").ErrorResponse,
			wantStatus:  http.StatusUnauthorized,
			wantText:    "Unauthorized",
		},
		{
			name:        "forbidden uses its default message",
			errResponse: apperrors.NewForbiddenResponse("").ErrorResponse,
			wantStatus:  http.StatusForbidden,
			wantText:    "Forbidden",
		},
		{
			name:        "request timeout uses its default message",
			errResponse: apperrors.NewRequestTimeoutResponse("").ErrorResponse,
			wantStatus:  http.StatusRequestTimeout,
			wantText:    "Request Timeout",
		},
		{
			name:        "precondition required uses its default message",
			errResponse: apperrors.NewPreconditionRequiredResponse("").ErrorResponse,
			wantStatus:  http.StatusPreconditionRequired,
			wantText:    "Precondition Required",
		},
		{
			name:        "internal server error uses its default message",
			errResponse: apperrors.NewInternalServerErrorResponse("").ErrorResponse,
			wantStatus:  http.StatusInternalServerError,
			wantText:    "Internal Server Error",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, testCase.wantStatus, testCase.errResponse.HTTPStatusCode)
			assert.Equal(t, testCase.wantText, testCase.errResponse.StatusText)
			assert.NotEmpty(
				t,
				testCase.errResponse.Message,
				"an empty message must fall back to the constructor default",
			)
		})
	}
}

func TestErrorResponseConstructorsKeepExplicitMessages(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "custom 400", apperrors.NewBadRequestResponse("custom 400").Message)
	assert.Equal(t, "custom 401", apperrors.NewUnauthorizedResponse("custom 401").Message)
	assert.Equal(t, "custom 403", apperrors.NewForbiddenResponse("custom 403").Message)
	assert.Equal(t, "custom 408", apperrors.NewRequestTimeoutResponse("custom 408").Message)
	assert.Equal(t, "custom 428", apperrors.NewPreconditionRequiredResponse("custom 428").Message)
	assert.Equal(t, "custom 500", apperrors.NewInternalServerErrorResponse("custom 500").Message)
}

func TestConvenienceResponses(t *testing.T) {
	t.Parallel()

	invalidBody := apperrors.NewInvalidRequestBodyResponse()
	assert.Equal(t, http.StatusBadRequest, invalidBody.HTTPStatusCode)
	assert.Equal(t, "Invalid request body", invalidBody.Message)

	missingHeader := apperrors.NewMissingRequiredHeaderResponse()
	assert.Equal(t, http.StatusPreconditionRequired, missingHeader.HTTPStatusCode)
	assert.Equal(t, "Missing required header", missingHeader.Message)

	authRequired := apperrors.NewAuthenticationRequiredResponse()
	assert.Equal(t, http.StatusUnauthorized, authRequired.HTTPStatusCode)
	assert.Equal(t, "Authentication required", authRequired.Message)

	accessDenied := apperrors.NewAccessDeniedResponse()
	assert.Equal(t, http.StatusForbidden, accessDenied.HTTPStatusCode)
	assert.Equal(t, "Access denied", accessDenied.Message)

	timeout := apperrors.NewTimeoutResponse()
	assert.Equal(t, http.StatusRequestTimeout, timeout.HTTPStatusCode)
	assert.Equal(t, "Request processing timeout", timeout.Message)

	panicRecovery := apperrors.NewPanicRecoveryResponse()
	assert.Equal(t, http.StatusInternalServerError, panicRecovery.HTTPStatusCode)
	assert.Equal(t, "An unexpected error occurred", panicRecovery.Message)
}

func TestErrorResponseRenderSetsChiStatus(t *testing.T) {
	t.Parallel()

	responseRecorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)

	err := apperrors.NewBadRequestResponse("boom").Render(responseRecorder, request)
	require.NoError(t, err)
	status, ok := request.Context().Value(render.StatusCtxKey).(int)
	require.True(t, ok, "Render must record the status code in the request context")
	assert.Equal(t, http.StatusBadRequest, status)
}
