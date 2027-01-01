package auth

import (
	"context"

	"github.com/lestrrat-go/jwx/v4/jwt"

	"github.com/Roshick/go-autumn-web/contextutils"
)

// Principal is the authenticated identity produced by an Authenticator and
// placed into the request context by NewAuthorizationMiddleware.
//
// Subject is the authenticated identity's name: the username for basic
// authentication, the token subject ("sub") claim for bearer token
// authentication. JWT is the verified token for bearer token
// authentication, nil for every other authentication method.
type Principal struct {
	Subject string
	JWT     jwt.Token
}

// ContextWithPrincipal places the principal into the context. Handlers
// should read it back with PrincipalFromContext; the authorization
// middleware does this automatically once an Authenticator succeeds.
func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context {
	return contextutils.WithValue(ctx, principal)
}

// PrincipalFromContext returns the principal placed into the context by
// NewAuthorizationMiddleware, or nil when no principal is present.
//
// A nil result means "not authenticated" (or "no authorization middleware
// ran"); a non-nil result carries the identity produced by whichever
// Authenticator accepted the request.
func PrincipalFromContext(ctx context.Context) *Principal {
	return contextutils.GetValue[Principal](ctx)
}
