package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/rakunlabs/turna/pkg/utils/jwks"
)

var (
	ErrKIDNotFound  = jwks.ErrKIDNotFound
	ErrTokenInvalid = fmt.Errorf("token is invalid")
)

// asymmetricMethods are the signing algorithms accepted for session tokens;
// keys come from public JWK Sets, so HMAC is never valid.
var asymmetricMethods = []string{
	"RS256", "RS384", "RS512",
	"PS256", "PS384", "PS512",
	"ES256", "ES384", "ES512",
	"EdDSA",
}

const (
	// jwksTimeout bounds one JWK Set fetch.
	jwksTimeout = 10 * time.Second
	// jwksUnknownKIDInterval is the minimum time between fetches of one JWK
	// Set caused by unknown key ids, which anyone can send.
	jwksUnknownKIDInterval = 10 * time.Second
)

type InfProviderCert interface {
	GetCertURL() string
	GetName() string
}

type InfKeyFunc interface {
	Keyfunc(token *jwt.Token) (any, error)
}

type InfKeyFuncParser interface {
	InfKeyFunc
	ParseWithClaims(tokenString string, claims jwt.Claims) (*jwt.Token, error)
}

type JwkKeyFuncParse struct {
	KeyFunc func(token *jwt.Token) (any, error)

	// close stops the background refresh goroutines of the remote JWK Sets
	// behind this keyfunc, if any.
	close func()
}

// EndBackground stops the background refresh goroutines of the remote JWK
// Sets behind this keyfunc, if any. Call it when the keyfunc is replaced.
func (j *JwkKeyFuncParse) EndBackground() {
	if j.close != nil {
		j.close()
	}
}

func (j *JwkKeyFuncParse) Keyfunc(token *jwt.Token) (any, error) {
	if j.KeyFunc != nil {
		return j.KeyFunc(token)
	}

	return nil, fmt.Errorf("not implemented")
}

func (j *JwkKeyFuncParse) ParseWithClaims(tokenString string, claims jwt.Claims) (*jwt.Token, error) {
	// Parse the JWT.
	token, err := jwt.ParseWithClaims(tokenString, claims, j.Keyfunc,
		jwt.WithValidMethods(asymmetricMethods),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(DefaultLeeway),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to parse the JWT: %w", err)
	}

	// Check if the token is valid.
	if !token.Valid {
		return nil, ErrTokenInvalid
	}

	return token, nil
}

type KeyFuncMulti struct {
	givenJwks InfKeyFunc
	multiJWKS *MultipleJWKS
}

func (k *KeyFuncMulti) KeySelectorFirst(multiJWKS *MultipleJWKS, token *jwt.Token) (any, error) {
	if k.givenJwks != nil {
		key, err := k.givenJwks.Keyfunc(token)
		if err == nil {
			return key, nil
		}
		if !errors.Is(err, ErrKIDNotFound) {
			return nil, err
		}
	}

	v, err := KeySelectorFirst(multiJWKS, token)
	if err != nil {
		return nil, err
	}

	token.Header["provider_name"] = v.Name

	return v.Key, nil
}

// KeySelectorFirst returns the first key found in the multiple JWK Sets. When
// no set knows the key, the sets are fetched again (rate limited) to pick up
// rotated keys before their next background refresh.
func KeySelectorFirst(multiJWKS *MultipleJWKS, token *jwt.Token) (*KeyFound, error) {
	for _, name := range multiJWKS.order {
		key, err := multiJWKS.sets[name].Keyfunc(token)
		if err == nil {
			return &KeyFound{
				Key:  key,
				Name: name.Name,
			}, nil
		}
	}

	if kid, _ := token.Header["kid"].(string); kid != "" {
		for _, name := range multiJWKS.order {
			set := multiJWKS.sets[name]
			set.RefreshIfOlder(jwksUnknownKIDInterval)

			if key, err := set.Keyfunc(token); err == nil {
				return &KeyFound{
					Key:  key,
					Name: name.Name,
				}, nil
			}
		}
	}

	return nil, fmt.Errorf("failed to find key ID in multiple JWKS: %w", ErrKIDNotFound)
}

type KeyFound struct {
	Key  any
	Name string
}

func (k *KeyFuncMulti) Keyfunc(token *jwt.Token) (any, error) {
	return k.multiJWKS.Keyfunc(token)
}

// MultiJWTKeyFunc returns a jwt.Keyfunc with multiple JWK Sets.
//
// Doesn't support introspect and noops, it will ignore them.
func MultiJWTKeyFunc(providers []InfProviderCert, opts ...OptionJWK) (*JwkKeyFuncParse, error) {
	opt := GetOptionJWK(opts...)
	keyFuncOpt := MapOptionJWKS(opt)

	multi := map[MultipleJWKSKey]jwks.Options{}
	for _, provider := range providers {
		certURL := provider.GetCertURL()
		if certURL == "" {
			return nil, fmt.Errorf("no cert URL")
		}

		multi[MultipleJWKSKey{
			URL:  certURL,
			Name: provider.GetName(),
		}] = keyFuncOpt
	}

	if len(multi) == 0 && opt.KeyFunc != nil {
		return &JwkKeyFuncParse{
			KeyFunc: opt.KeyFunc.Keyfunc,
		}, nil
	}

	multiKeyFunc := &KeyFuncMulti{
		givenJwks: opt.KeyFunc,
	}
	jwks, err := GetMultiple(multi, MultipleOptions{
		KeySelector: multiKeyFunc.KeySelectorFirst,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to getMultiple: %w", err)
	}

	multiKeyFunc.multiJWKS = jwks

	return &JwkKeyFuncParse{
		KeyFunc: multiKeyFunc.Keyfunc,
		close:   jwks.EndBackground,
	}, nil
}

func GetOptionJWK(opts ...OptionJWK) optionsJWK {
	option := optionsJWK{
		RefreshErrorHandler: func(err error) {
			slog.Warn("failed to refresh jwt.Keyfunc", "err", err.Error())
		},
		RefreshInterval: time.Minute * 5,
		Ctx:             context.Background(),
	}

	for _, opt := range opts {
		opt(&option)
	}

	return option
}

func MapOptionJWKS(opt optionsJWK) jwks.Options {
	return jwks.Options{
		Ctx:                 opt.Ctx,
		RefreshErrorHandler: opt.RefreshErrorHandler,
		RefreshInterval:     opt.RefreshInterval,
		Client:              opt.Client,
	}
}

type optionsJWK struct {
	Client              *http.Client
	RefreshErrorHandler func(err error)
	RefreshInterval     time.Duration
	Ctx                 context.Context
	Introspect          bool
	KeyFunc             InfKeyFunc
}

type OptionJWK func(options *optionsJWK)

// WithKeyFunc is used to set the given key function used to verify the token
// before checking the remote JWK Sets.
//
// The key function must return ErrKIDNotFound if the kid is not found so the
// lookup falls through to the remote JWK Sets.
func WithKeyFunc(keyFunc InfKeyFunc) OptionJWK {
	return func(options *optionsJWK) {
		options.KeyFunc = keyFunc
	}
}

func WithIntrospect(v bool) OptionJWK {
	return func(options *optionsJWK) {
		options.Introspect = v
	}
}

// WithRefreshErrorHandler sets the refresh error handler for the jwt.Key.
func WithRefreshErrorHandler(fn func(err error)) OptionJWK {
	return func(options *optionsJWK) {
		options.RefreshErrorHandler = fn
	}
}

// WithRefreshInterval sets the refresh interval for the jwt.Keyfunc default is 5 minutes.
func WithRefreshInterval(d time.Duration) OptionJWK {
	return func(options *optionsJWK) {
		options.RefreshInterval = d
	}
}

// WithClient is used to set the http.Client used to fetch the JWKs.
func WithClient(client *http.Client) OptionJWK {
	return func(options *optionsJWK) {
		options.Client = client
	}
}

// WithContext is used to set the context used to fetch the JWKs.
func WithContext(ctx context.Context) OptionJWK {
	return func(options *optionsJWK) {
		options.Ctx = ctx
	}
}

// ErrMultipleJWKSSize is returned when GetMultiple is called without any remote JWK Set resource.
var ErrMultipleJWKSSize = errors.New("multiple JWKS must have one or more remote JWK Set resources")

// GetMultiple creates a new MultipleJWKS. A map of length one or more JWKS URLs to Options is required.
func GetMultiple(multiple map[MultipleJWKSKey]jwks.Options, options MultipleOptions) (multiJWKS *MultipleJWKS, err error) {
	if len(multiple) < 1 {
		return nil, ErrMultipleJWKSSize
	}

	multiJWKS = &MultipleJWKS{
		sets:        make(map[MultipleJWKSKey]*jwks.JWKS, len(multiple)),
		keySelector: options.KeySelector,
	}

	for u, opts := range multiple {
		set, err := jwks.Get(u.URL, opts)
		if err != nil {
			multiJWKS.EndBackground()

			return nil, fmt.Errorf("failed to get JWKS from %q: %w", u, err)
		}
		multiJWKS.sets[MultipleJWKSKey{
			URL:  u.URL,
			Name: u.Name,
		}] = set
	}

	multiJWKS.order = slices.SortedFunc(maps.Keys(multiJWKS.sets), func(a, b MultipleJWKSKey) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.URL, b.URL))
	})

	return multiJWKS, nil
}

// MultipleJWKS manages multiple JWKS and has a field for jwt.Keyfunc.
type MultipleJWKS struct {
	keySelector func(multiJWKS *MultipleJWKS, token *jwt.Token) (key any, err error)
	sets        map[MultipleJWKSKey]*jwks.JWKS // No lock is required because this map is read-only after initialization.
	// order is the deterministic lookup order of sets, sorted by provider name.
	order []MultipleJWKSKey
}

// Keyfunc matches the signature of github.com/golang-jwt/jwt/v5's jwt.Keyfunc function.
func (m *MultipleJWKS) Keyfunc(token *jwt.Token) (any, error) {
	return m.keySelector(m, token)
}

// EndBackground stops the background refresh goroutine of every remote JWK
// Set in this group.
func (m *MultipleJWKS) EndBackground() {
	for _, set := range m.sets {
		set.EndBackground()
	}
}

type MultipleJWKSKey struct {
	URL  string
	Name string
}

type MultipleOptions struct {
	KeySelector func(multiJWKS *MultipleJWKS, token *jwt.Token) (key any, err error)
}
