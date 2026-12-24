package login

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/session"
)

type mfaIssuer struct{ form url.Values }

func (f *mfaIssuer) Keyfunc(*jwt.Token) (any, error) { return nil, session.ErrKIDNotFound }

func (f *mfaIssuer) IssueToken(_ *http.Request, form url.Values) ([]byte, int, error) {
	f.form = form

	return []byte(`{"error":"mfa_required","error_description":"totp code required"}`), http.StatusUnauthorized, nil
}

// The page needs the machine code to ask for the second factor and the code
// has to reach the issuer.
func TestPasswordFlowTOTP(t *testing.T) {
	issuer := &mfaIssuer{}
	session.IssuerRegistry.Set("mfa-auth", issuer)
	session.GlobalRegistry.Set("mfa-session", &session.Session{Provider: map[string]session.Provider{
		"local": {AuthMiddleware: "mfa-auth", Oauth2: &session.Oauth2{ClientID: "ui"}},
	}})
	m := &Login{SessionMiddleware: "mfa-session"}

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		m.PasswordFlow(rec, httptest.NewRequest(http.MethodPost, "/login/auth/token/local", strings.NewReader(body)))

		return rec
	}

	rec := post(`{"username":"u","password":"p"}`)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"error":"mfa_required"`) {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if issuer.form.Has("totp") {
		t.Fatal("empty totp must not be sent")
	}

	post(`{"username":"u","password":"p","totp":" 123456 "}`)
	if got := issuer.form.Get("totp"); got != "123456" {
		t.Fatalf("totp = %q", got)
	}
}
