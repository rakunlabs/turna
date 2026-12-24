package session

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/rakunlabs/turna/pkg/server/http/tcontext"
)

func signedAccess(t *testing.T, key *rsa.PrivateKey, kid string) string {
	t.Helper()

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, validClaims())
	token.Header["kid"] = kid
	raw, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}

	return raw
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	return key
}

func login(t *testing.T, m *Session, access string) *http.Request {
	t.Helper()

	rec := httptest.NewRecorder()
	if err := m.SetLoginToken(rec, httptest.NewRequest(http.MethodPost, "/", nil), tokenBody(t, access, "refresh-1"), "turna", AuthenticationMethodPassword); err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodGet, "/app", nil)
	r.Header.Set("Accept", "text/html")
	r.AddCookie(rec.Result().Cookies()[0])
	_, r = tcontext.New(httptest.NewRecorder(), r)

	return r
}

func TestIsRefreshNeedWithoutExp(t *testing.T) {
	need, err := IsRefreshNeed(unsignedJWT(t, jwt.MapClaims{"sub": "user"}))
	if err != nil || need {
		t.Fatalf("need = %v err = %v", need, err)
	}
}

// Headers mapped by a provider other than the authenticated one must not pass
// through from the client.
func TestClaimHeadersOfOtherProvidersAreRemoved(t *testing.T) {
	key := newKey(t)
	m := newValidateSession(t, key, Provider{ClaimHeader: map[string]string{"X-Name": "preferred_username"}})
	m.Provider["other"] = Provider{ClaimHeader: map[string]string{"X-Groups": "groups", "X-Keep": ""}}

	_, r := tcontext.New(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	r.Header.Set("Authorization", "Bearer "+signedAccess(t, key, "kid-1"))
	r.Header.Set("X-Groups", "admin")
	r.Header.Set("X-Name", "admin")
	r.Header.Set("X-Keep", "kept")

	called := false
	m.Do(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		called = true
		if v := r.Header.Get("X-Groups"); v != "" {
			t.Errorf("X-Groups = %q", v)
		}
		if v := r.Header.Get("X-Name"); v != "user1" {
			t.Errorf("X-Name = %q", v)
		}
		if v := r.Header.Get("X-Keep"); v != "kept" {
			t.Errorf("X-Keep = %q", v)
		}
	}), httptest.NewRecorder(), r)
	if !called {
		t.Fatal("request was not passed on")
	}
}

func TestRefreshKeepsOmittedFields(t *testing.T) {
	fresh := unsignedJWT(t, jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix()})
	m, cookie := sessionWithIssuer(t, "omitting-auth", &statusIssuer{status: http.StatusOK, body: `{"access_token":"` + fresh + `","custom":1}`})

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(cookie)
	before, _, err := m.GetTokenData(r)
	if err != nil {
		t.Fatal(err)
	}
	before.IDToken = "id"

	got, err := m.refreshSession(httptest.NewRecorder(), r, "turna", before)
	if err != nil {
		t.Fatal(err)
	}
	stored, _, err := m.GetTokenData(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []*TokenData{got, stored} {
		if token.AccessToken != fresh || token.RefreshToken != before.RefreshToken || token.IDToken != "id" {
			t.Fatalf("token = %+v", token)
		}
	}

	rotated, err := keepOmittedFields([]byte(`{"access_token":"a","refresh_token":"new"}`), before)
	if err != nil {
		t.Fatal(err)
	}
	if token, _ := ParseToken(rotated); token.RefreshToken != "new" {
		t.Fatalf("rotated refresh token replaced: %+v", token)
	}
}

type blockingIssuer struct {
	statusIssuer
	started chan struct{}
	release chan struct{}
}

func (f *blockingIssuer) IssueToken(r *http.Request, _ url.Values) ([]byte, int, error) {
	close(f.started)
	select {
	case <-r.Context().Done():
		return nil, 0, r.Context().Err()
	case <-f.release:
		return []byte(f.body), http.StatusOK, nil
	}
}

// A client that disconnects during a refresh must not lose the result: the
// refresh token may already be used up.
func TestRefreshSurvivesClientDisconnect(t *testing.T) {
	fresh := unsignedJWT(t, jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix()})
	issuer := &blockingIssuer{
		statusIssuer: statusIssuer{body: `{"access_token":"` + fresh + `","refresh_token":"new"}`},
		started:      make(chan struct{}), release: make(chan struct{}),
	}
	m, cookie := sessionWithIssuer(t, "blocking-auth", issuer)

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(cookie)
	token, _, err := m.GetTokenData(r)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(r.Context())
	done := make(chan error, 1)
	go func() {
		_, err := m.refreshSession(httptest.NewRecorder(), r.WithContext(ctx), "turna", token)
		done <- err
	}()

	<-issuer.started
	cancel()
	time.Sleep(20 * time.Millisecond)
	close(issuer.release)

	if err := <-done; err != nil {
		t.Fatalf("refresh aborted: %v", err)
	}
	if stored, _, err := m.GetTokenData(r); err != nil || stored.RefreshToken != "new" {
		t.Fatalf("stored = %+v err = %v", stored, err)
	}
}

// An unreachable provider_source says nothing about the session.
func TestProviderSourceDownKeepsSession(t *testing.T) {
	m := newFileSession(t)
	m.Action.Token.LoginPath = "/login/"
	fetches := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches++
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	m.ProviderSource = &ProviderSource{URL: srv.URL}
	if err := m.InitProviderSource(); err != nil {
		t.Fatal(err)
	}
	if err := m.SetAction(); err != nil {
		t.Fatal(err)
	}

	expired := unsignedJWT(t, jwt.MapClaims{"exp": time.Now().Add(-time.Minute).Unix()})
	for name, access := range map[string]string{"valid": signedAccess(t, newKey(t), "new"), "expired": expired} {
		t.Run(name, func(t *testing.T) {
			r := login(t, m, access)
			rec := httptest.NewRecorder()
			m.Do(http.NotFoundHandler(), rec, r)

			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status = %d", rec.Code)
			}
			if _, _, err := m.GetTokenData(r); err != nil {
				t.Fatalf("session lost: %v", err)
			}
		})
	}
	if fetches != 1 {
		t.Fatalf("fetches = %d, want 1 within the retry interval", fetches)
	}
}

// A provider list whose JWKS was unreachable must recover on its own.
func TestProviderSourceRetriesFailedKeyFunc(t *testing.T) {
	key := newKey(t)
	up := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !up {
			w.WriteHeader(http.StatusBadGateway)

			return
		}
		writeJWKS(w, "kid-1", &key.PublicKey)
	}))
	t.Cleanup(srv.Close)

	issuer := &fakeProviderIssuer{kid: "none"}
	issuer.set(map[string]Provider{"remote": {SkipAudienceCheck: true, Oauth2: &Oauth2{CertURL: srv.URL}}}, 1)
	IssuerRegistry.Set("retry-auth", issuer)

	m := &Session{
		ProviderSource: &ProviderSource{AuthMiddleware: "retry-auth", TTL: 10 * time.Millisecond},
		Action:         Action{Token: &Token{}},
		ctx:            t.Context(),
	}
	if err := m.SetAction(); err != nil {
		t.Fatal(err)
	}

	raw := signedAccess(t, key, "kid-1")
	m.providerRefresh()
	if _, _, err := m.ValidateAccessToken(t.Context(), raw); !IsUnavailable(err) {
		t.Fatalf("err = %v, want unavailable", err)
	}

	up = true
	time.Sleep(20 * time.Millisecond)
	m.providerRefresh()
	if _, _, err := m.ValidateAccessToken(t.Context(), raw); err != nil {
		t.Fatalf("keys not loaded after recovery: %v", err)
	}
}

func writeJWKS(w http.ResponseWriter, kid string, key *rsa.PublicKey) {
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
		"kid": kid, "kty": "RSA", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}})
}

// With an unknown signing key the provider decides through a refresh.
func TestUnknownKeyAsksProvider(t *testing.T) {
	key := newKey(t)

	tests := map[string]struct {
		tokenStatus int
		freshKid    string
		wantStatus  int
		wantSession bool
	}{
		"provider rejects":        {http.StatusBadRequest, "", http.StatusTemporaryRedirect, false},
		"provider renews":         {http.StatusOK, "kid-1", http.StatusOK, true},
		"keys still lag behind":   {http.StatusOK, "kid-2", http.StatusServiceUnavailable, true},
		"provider is unavailable": {http.StatusBadGateway, "", http.StatusServiceUnavailable, true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/certs", func(w http.ResponseWriter, _ *http.Request) { writeJWKS(w, "kid-1", &key.PublicKey) })
			mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.tokenStatus)
				if tt.tokenStatus == http.StatusOK {
					_, _ = w.Write([]byte(`{"access_token":"` + signedAccess(t, key, tt.freshKid) + `"}`))
				}
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)

			m := newFileSession(t)
			m.ctx = t.Context()
			m.Action.Token.LoginPath = "/login/"
			m.Provider = map[string]Provider{"turna": {SkipAudienceCheck: true, Oauth2: &Oauth2{CertURL: srv.URL + "/certs", TokenURL: srv.URL + "/token"}}}
			if err := m.SetAction(); err != nil {
				t.Fatal(err)
			}

			r := login(t, m, signedAccess(t, key, "unknown"))
			rec := httptest.NewRecorder()
			m.Do(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }), rec, r)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if _, _, err := m.GetTokenData(r); (err == nil) != tt.wantSession {
				t.Fatalf("session err = %v, want kept %v", err, tt.wantSession)
			}
		})
	}
}
