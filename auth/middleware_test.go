//nolint:testpackage // the tests exercise unexported internals of the auth package
package auth

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAllowBasicAuthUser(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		options        AllowBasicAuthUserOptions
		authHeader     string
		expectedResult bool
	}{
		{
			name:           "valid credentials",
			options:        AllowBasicAuthUserOptions{Username: "testuser", Password: "testpass"},
			authHeader:     "Basic " + base64.StdEncoding.EncodeToString([]byte("testuser:testpass")),
			expectedResult: true,
		},
		{
			name:           "invalid username",
			options:        AllowBasicAuthUserOptions{Username: "testuser", Password: "testpass"},
			authHeader:     "Basic " + base64.StdEncoding.EncodeToString([]byte("wronguser:testpass")),
			expectedResult: false,
		},
		{
			name:           "invalid password",
			options:        AllowBasicAuthUserOptions{Username: "testuser", Password: "testpass"},
			authHeader:     "Basic " + base64.StdEncoding.EncodeToString([]byte("testuser:wrongpass")),
			expectedResult: false,
		},
		{
			name:           "no auth header",
			options:        AllowBasicAuthUserOptions{Username: "testuser", Password: "testpass"},
			authHeader:     "",
			expectedResult: false,
		},
		{
			name:           "empty credentials in options",
			options:        AllowBasicAuthUserOptions{Username: "", Password: ""},
			authHeader:     "Basic " + base64.StdEncoding.EncodeToString([]byte(":")),
			expectedResult: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			authenticator := AllowBasicAuthUser(tt.options)

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}

			principal, err := authenticator(req)
			if tt.expectedResult {
				require.NoError(t, err)
				require.NotNil(t, principal)
				assert.Equal(t, tt.options.Username, principal.Subject)
				assert.Nil(t, principal.JWT, "basic auth produces no JWT")
			} else {
				require.Error(t, err)
				assert.Nil(t, principal)
			}
		})
	}
}

func TestRejectAll(t *testing.T) {
	t.Parallel()
	authenticator := RejectAll()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	principal, err := authenticator(req)
	require.Error(t, err)
	assert.Nil(t, principal)
}

func TestDefaultAuthorizationMiddlewareOptions(t *testing.T) {
	t.Parallel()
	opts := DefaultAuthorizationMiddlewareOptions()

	require.NotNil(t, opts)
	assert.Len(t, opts.Authenticators, 1)
	assert.NotNil(t, opts.ErrorResponse)
}

func TestNewAuthorizationMiddleware(t *testing.T) {
	t.Parallel()
	t.Run("with nil options", func(t *testing.T) {
		t.Parallel()
		middleware := NewAuthorizationMiddleware(nil)
		assert.NotNil(t, middleware)
	})

	t.Run("authorization success stores principal in context", func(t *testing.T) {
		t.Parallel()
		opts := &AuthorizationMiddlewareOptions{
			Authenticators: []Authenticator{
				func(_ *http.Request) (*Principal, error) {
					return &Principal{Subject: "testuser"}, nil
				},
			},
		}

		middleware := NewAuthorizationMiddleware(opts)

		var seenPrincipal *Principal
		handlerCalled := false
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			handlerCalled = true
			seenPrincipal = PrincipalFromContext(req.Context())
			w.WriteHeader(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		assert.True(t, handlerCalled)
		assert.Equal(t, http.StatusOK, rr.Code)
		require.NotNil(t, seenPrincipal)
		assert.Equal(t, "testuser", seenPrincipal.Subject)
	})

	t.Run("authorization failure", func(t *testing.T) {
		t.Parallel()
		opts := &AuthorizationMiddlewareOptions{
			Authenticators: []Authenticator{
				func(_ *http.Request) (*Principal, error) {
					return nil, assert.AnError
				},
			},
			ErrorResponse: DefaultAuthorizationMiddlewareOptions().ErrorResponse,
		}

		middleware := NewAuthorizationMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		assert.False(t, handlerCalled)
		assert.Equal(t, http.StatusUnauthorized, rr.Code)
	})

	t.Run("multiple authenticators, second succeeds", func(t *testing.T) {
		t.Parallel()
		opts := &AuthorizationMiddlewareOptions{
			Authenticators: []Authenticator{
				func(_ *http.Request) (*Principal, error) {
					return nil, assert.AnError // first one rejects
				},
				func(_ *http.Request) (*Principal, error) {
					return &Principal{Subject: "second"}, nil
				},
			},
		}

		middleware := NewAuthorizationMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
			w.WriteHeader(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		assert.True(t, handlerCalled)
		assert.Equal(t, http.StatusOK, rr.Code)
	})

	t.Run("nil principal without error is treated as failure", func(t *testing.T) {
		t.Parallel()
		opts := &AuthorizationMiddlewareOptions{
			Authenticators: []Authenticator{
				func(_ *http.Request) (*Principal, error) {
					//nolint:nilnil // the whole point of the test: the middleware must treat (nil, nil) as a failure
					return nil, nil // broken authenticator: no principal, no error
				},
			},
			ErrorResponse: DefaultAuthorizationMiddlewareOptions().ErrorResponse,
		}

		middleware := NewAuthorizationMiddleware(opts)

		handlerCalled := false
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			handlerCalled = true
		})

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()

		middleware(testHandler).ServeHTTP(rr, req)

		assert.False(t, handlerCalled, "middleware must fail closed")
		assert.Equal(t, http.StatusUnauthorized, rr.Code)
	})
}
