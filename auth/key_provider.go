package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jwx-go/jwkfetch/v4"
	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jws"
)

// ErrRemoteKeySetKeyIDMissing is returned by RemoteKeySetProvider.FetchKeys
// when the token's protected header carries no "kid" field. A remote key set
// can only be searched by "kid", so a token without one can never be
// resolved. Callers can detect this case with errors.Is.
var ErrRemoteKeySetKeyIDMissing = errors.New(`use of remote key set requires that the payload contains a "kid" field in the protected header`)

// ErrRemoteKeySetKeyNotFound is returned by RemoteKeySetProvider.FetchKeys
// when the JWK Set was fetched successfully but does not contain the key with
// the token's "kid". This makes key rotation problems (tokens signed with a
// key the issuer no longer publishes) distinguishable from transport or
// configuration errors via errors.Is.
var ErrRemoteKeySetKeyNotFound = errors.New("no key with this kid found in remote key set")

// NewRemoteKeySetProvider returns a jws.KeyProvider that looks up keys by "kid" in the JWK Set at keySetURL.
// If f is nil, a jwkfetch client is used that is only allowed to fetch keySetURL.
func NewRemoteKeySetProvider(keySetURL string, f jwk.Fetcher) jws.KeyProvider {
	if f == nil {
		f = jwkfetch.NewClient(jwkfetch.WithWhitelist(jwkfetch.NewMapWhitelist().Add(keySetURL)))
	}

	return &RemoteKeySetProvider{
		keySetURL: keySetURL,
		fetcher:   f,
	}
}

type RemoteKeySetProvider struct {
	keySetURL string
	fetcher   jwk.Fetcher
}

func (p RemoteKeySetProvider) FetchKeys(ctx context.Context, sink jws.KeySink, sig *jws.Signature, _ *jws.Message) error {
	kid, ok := sig.ProtectedHeaders().KeyID()
	if !ok {
		return ErrRemoteKeySetKeyIDMissing
	}

	set, err := p.fetcher.Fetch(ctx, p.keySetURL)
	if err != nil {
		return fmt.Errorf(`failed to fetch %q: %w`, p.keySetURL, err)
	}

	key, ok := set.LookupKeyID(kid)
	if !ok {
		// Returning an error (rather than an empty sink) lets callers tell
		// key rotation problems apart from other failures via errors.Is.
		// jwx fails the parse either way when no usable key reaches the sink.
		return fmt.Errorf("%w: %q", ErrRemoteKeySetKeyNotFound, kid)
	}

	algs, err := jws.AlgorithmsForKey(key)
	if err != nil {
		return fmt.Errorf(`failed to get a list of signature methods for key type %s: %w`, key.KeyType(), err)
	}

	hdrAlg, ok := sig.ProtectedHeaders().Algorithm()
	if ok {
		for _, alg := range algs {

			if hdrAlg != alg {
				continue
			}

			sink.Key(alg, key)
			break
		}
	}
	return nil
}
