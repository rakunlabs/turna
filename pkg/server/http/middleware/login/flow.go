package login

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/rakunlabs/turna/pkg/server/http/httputil"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/oauth2/auth"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/session"
)

type TokenRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	RememberMe bool   `json:"remember_me"`
	// TOTP is the authenticator or recovery code, sent after the auth
	// middleware answered mfa_required.
	TOTP string `json:"totp"`
}

const codeFlowSuccessPage = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Sign-in complete</title></head>
<body>
<p>Sign-in complete. You can close this window.</p>
<script>
(() => {
  // With COOP-enabled providers the opener reference may be severed; the
  // parent login page also polls its own flow-scoped auth_verify cookie, so
  // the message is only a fast path.
  if (window.opener && !window.opener.closed) {
    window.opener.postMessage("turna:login:success", window.location.origin);
    window.opener.focus();
  }
  // Browsers may refuse to close this window (e.g. after a COOP
  // browsing-context swap). Never navigate it anywhere as a fallback; the
  // parent page owns the post-login navigation.
  window.close();
})();
</script>
</body>
</html>`

func writeCodeFlowSuccess(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(codeFlowSuccessPage))
}

func (m *Login) CodeFlowInit(w http.ResponseWriter, r *http.Request, providerName string) {
	// The popup that started this flow polls a cookie named after its own
	// flow id, so only that window is woken up when the callback lands.
	flow := sanitizeFlowID(r.URL.Query().Get(flowQueryParam))
	m.RemoveSuccess(w, flow)

	state, err := auth.NewState()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}

	rememberMe, _ := strconv.ParseBool(r.URL.Query().Get("remember_me"))
	// the flow id has to survive the round trip to the provider, and the
	// provider only echoes back state, so park it in the state cookie
	m.SetState(w, state, StateInfo{RememberMe: m.rememberMe(rememberMe), Flow: flow})

	sessionM := session.GlobalRegistry.Get(m.SessionMiddleware)
	if sessionM == nil {
		writeError(w, http.StatusInternalServerError, "session middleware not found")

		return
	}

	provider, _ := sessionM.GetProvider(providerName)
	if provider.Oauth2 == nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("provider %q not found", providerName))

		return
	}

	authCodeURL, err := m.AuthCodeURL(r, state, providerName, provider.Oauth2)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}

	httputil.Redirect(w, http.StatusTemporaryRedirect, authCodeURL)
}

func (m *Login) CodeFlow(w http.ResponseWriter, r *http.Request) {
	pathSplit := strings.Split(r.URL.Path, "/")
	providerName := pathSplit[len(pathSplit)-1]

	sessionM := session.GlobalRegistry.Get(m.SessionMiddleware)
	if sessionM == nil {
		writeError(w, http.StatusInternalServerError, "session middleware not found")

		return
	}

	var oauth2 *session.Oauth2
	if v, ok := sessionM.GetProvider(providerName); ok && v.Oauth2 != nil {
		oauth2 = v.Oauth2
	}

	if oauth2 == nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("provider %q not found", providerName))

		return
	}

	// get the token from the request
	query := r.URL.Query()
	code := query.Get("code")
	if code == "" {
		m.CodeFlowInit(w, r, providerName)

		return
	}

	state := query.Get("state")
	// check state
	stateInfo, err := m.CheckState(w, r, state)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "state is not valid")

		return
	}

	// get token from provider
	data, statusCode, err := m.CodeToken(r, code, providerName, oauth2, m.rememberMe(stateInfo.RememberMe))
	if err != nil {
		respondUpstreamError(w, statusCode, err)

		return
	}

	if err := sessionM.SetLoginToken(w, r, data, providerName, session.AuthenticationMethodCode); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}

	// pop-up close window
	m.SetSuccess(w, stateInfo.Flow, "true")
	writeCodeFlowSuccess(w)
}

func (m *Login) PasswordFlow(w http.ResponseWriter, r *http.Request) {
	pathSplit := strings.Split(r.URL.Path, "/")
	providerName := pathSplit[len(pathSplit)-1]

	// save token in session
	sessionM := session.GlobalRegistry.Get(m.SessionMiddleware)
	if sessionM == nil {
		writeError(w, http.StatusInternalServerError, "session middleware not found")

		return
	}

	provider, providerOK := sessionM.GetProvider(providerName)

	var oauth2 *session.Oauth2
	if providerOK && provider.Oauth2 != nil {
		oauth2 = provider.Oauth2
	}

	if oauth2 == nil {
		writeError(w, http.StatusNotFound, fmt.Sprintf("provider %q not found", providerName))

		return
	}

	var request TokenRequest

	if err := httputil.DecodeJSON(r.Body, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())

		return
	}

	// get Token from provider; in-process when the provider is backed by an
	// auth middleware, otherwise over HTTP with token_url.
	var (
		data       []byte
		statusCode int
		err        error
	)

	rememberMe := m.rememberMe(request.RememberMe)

	if provider.AuthMiddleware != "" {
		data, statusCode, err = m.IssuerPasswordToken(r, provider.AuthMiddleware, request.Username, request.Password, strings.TrimSpace(request.TOTP), rememberMe, oauth2)
	} else {
		data, statusCode, err = m.PasswordToken(r.Context(), request.Username, request.Password, strings.TrimSpace(request.TOTP), rememberMe, oauth2)
	}

	if err != nil {
		respondUpstreamError(w, statusCode, err)

		return
	}

	if err := sessionM.SetLoginToken(w, r, data, providerName, session.AuthenticationMethodPassword); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}

	httputil.NoContent(w, http.StatusNoContent)
}

// PasskeyFlow proxies WebAuthn begin/finish ceremonies to an in-process
// auth middleware; a finish response with tokens is stored in the session.
func (m *Login) PasskeyFlow(w http.ResponseWriter, r *http.Request) {
	pathSplit := strings.Split(r.URL.Path, "/")
	providerName := pathSplit[len(pathSplit)-1]

	sessionM := session.GlobalRegistry.Get(m.SessionMiddleware)
	if sessionM == nil {
		writeError(w, http.StatusInternalServerError, "session middleware not found")

		return
	}

	provider, ok := sessionM.GetProvider(providerName)
	if !ok || provider.Oauth2 == nil || (provider.AuthMiddleware == "" && provider.Oauth2.PasskeyURL == "") {
		writeError(w, http.StatusNotFound, fmt.Sprintf("provider %q not found", providerName))

		return
	}

	// decode the payload and inject the provider's client credentials
	payload := map[string]any{}
	if err := httputil.DecodeJSON(r.Body, &payload); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())

		return
	}

	if m.Info.DisableRememberMe {
		// the auth middleware reads remember_me from the proxied ceremony
		// payload; absent means a standard session.
		delete(payload, "remember_me")
	}

	payload["client_id"] = provider.Oauth2.ClientID
	if provider.Oauth2.ClientSecret != "" {
		payload["client_secret"] = provider.Oauth2.ClientSecret
	}
	if len(provider.Oauth2.Scopes) > 0 {
		payload["scope"] = strings.Join(provider.Oauth2.Scopes, " ")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}

	var (
		respBody   []byte
		statusCode int
	)

	if provider.AuthMiddleware != "" {
		// in-process auth middleware
		passkeyIssuer, ok := session.IssuerRegistry.Get(provider.AuthMiddleware).(session.InfPasskey)
		if !ok {
			writeError(w, http.StatusInternalServerError, "issuer does not support passkey")

			return
		}

		respBody, statusCode, err = passkeyIssuer.PasskeyToken(r.Context(), r, body)
	} else {
		// remote auth middleware over HTTP
		respBody, statusCode, err = m.RemotePasskeyToken(r, provider.Oauth2.PasskeyURL, body)
	}

	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())

		return
	}

	// a finish response carries tokens; persist them in the session
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if statusCode >= 200 && statusCode <= 299 && json.Unmarshal(respBody, &token) == nil && token.AccessToken != "" {
		if err := sessionM.SetLoginToken(w, r, respBody, providerName, session.AuthenticationMethodPasskey); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())

			return
		}

		httputil.NoContent(w, http.StatusNoContent)

		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	_, _ = w.Write(respBody)
}
