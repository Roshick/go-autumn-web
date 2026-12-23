//nolint:testpackage // the tests exercise unexported internals of the auth package
package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"testing"

	"github.com/lestrrat-go/jwx/v4/jwa"
	"github.com/lestrrat-go/jwx/v4/jwk"
	"github.com/lestrrat-go/jwx/v4/jws"
	"github.com/lestrrat-go/jwx/v4/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testKeySetURL = "https://issuer.example/jwks.json"

type staticFetcher struct {
	set  jwk.Set
	urls []string
}

func (f *staticFetcher) Fetch(_ context.Context, url string) (jwk.Set, error) {
	f.urls = append(f.urls, url)
	return f.set, nil
}

func newSigningKey(t *testing.T, kid string) (jwk.Key, jwk.Set) {
	t.Helper()
	raw, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	priv, err := jwk.Import[jwk.Key](raw)
	require.NoError(t, err)
	require.NoError(t, priv.Set(jwk.KeyIDKey, kid))
	require.NoError(t, priv.Set(jwk.AlgorithmKey, jwa.RS256()))

	pub, err := jwk.PublicKeyOf(priv)
	require.NoError(t, err)
	set := jwk.NewSet()
	require.NoError(t, set.AddKey(pub))
	return priv, set
}

func signToken(t *testing.T, key jwk.Key) []byte {
	t.Helper()
	tok, err := jwt.NewBuilder().Subject("alice").Build()
	require.NoError(t, err)
	signed, err := jwt.Sign(tok, jwt.WithKey(jwa.RS256(), key))
	require.NoError(t, err)
	return signed
}

func TestRemoteKeySetProvider(t *testing.T) {
	t.Parallel()
	priv, set := newSigningKey(t, "key-1")
	fetcher := &staticFetcher{set: set}
	provider := NewRemoteKeySetProvider(testKeySetURL, fetcher)

	tok, err := jwt.Parse(signToken(t, priv), jwt.WithKeyProvider(provider))
	require.NoError(t, err)
	sub, _ := tok.Subject()
	assert.Equal(t, "alice", sub)
	assert.Equal(t, []string{testKeySetURL}, fetcher.urls)
}

func TestRemoteKeySetProviderUnknownKeyID(t *testing.T) {
	t.Parallel()
	priv, _ := newSigningKey(t, "key-1")
	_, otherSet := newSigningKey(t, "key-2")
	provider := NewRemoteKeySetProvider(testKeySetURL, &staticFetcher{set: otherSet})

	_, err := jwt.Parse(signToken(t, priv), jwt.WithKeyProvider(provider))
	require.Error(t, err)
	require.ErrorIs(t, err, ErrRemoteKeySetKeyNotFound,
		"unknown kid must be detectable via errors.Is so callers can distinguish key rotation from other failures")
	assert.Contains(t, err.Error(), "key-1")
}

func TestRemoteKeySetProviderMissingKeyID(t *testing.T) {
	t.Parallel()
	priv, set := newSigningKey(t, "key-1")
	require.NoError(t, priv.Remove(jwk.KeyIDKey))
	provider := NewRemoteKeySetProvider(testKeySetURL, &staticFetcher{set: set})

	_, err := jwt.Parse(signToken(t, priv), jwt.WithKeyProvider(provider))
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrRemoteKeySetKeyIDMissing)
}

func TestRemoteKeySetProviderDefaultFetcherIsWhitelisted(t *testing.T) {
	t.Parallel()
	provider, ok := NewRemoteKeySetProvider(testKeySetURL, nil).(*RemoteKeySetProvider)
	require.True(t, ok)
	require.NotNil(t, provider.fetcher)

	_, err := provider.fetcher.Fetch(t.Context(), "https://attacker.example/jwks.json")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "whitelist")
}

var _ jws.KeyProvider = (*RemoteKeySetProvider)(nil)
