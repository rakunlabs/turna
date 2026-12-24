package login

import (
	"context"
	"errors"
	"fmt"
	"github.com/rakunlabs/turna/pkg/server/registry"
	"html/template"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/rakunlabs/ok"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/oauth2/auth"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/oauth2/store"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/session"
	"github.com/rakunlabs/turna/pkg/server/http/tcontext"
)

// Login middleware gives a login page.
type Login struct {
	Path     Path     `cfg:"path"`
	Redirect Redirect `cfg:"redirect"`
	UI       UI       `cfg:"ui"`
	Info     Info     `cfg:"info"`
	Request  Request  `cfg:"request"`

	SessionMiddleware string `cfg:"session_middleware"`

	// AuthMiddleware names the in-process auth middleware whose token endpoint
	// redeems the response_type=code codes issued here. The code is then
	// written to that auth middleware's code store (database, memory or
	// redis). Empty picks the auth_middleware of the session provider, if any.
	AuthMiddleware string `cfg:"auth_middleware"`

	StateCookie   auth.Cookie `cfg:"state_cookie"`
	SuccessCookie auth.Cookie `cfg:"success_cookie"`

	// Store for response_type=code codes when no in-process auth middleware
	// redeems them. With a provider backed by auth_middleware the code is
	// written to that auth middleware's own code store instead, so this is
	// only needed (as a shared Redis) for a remote token endpoint.
	Store             store.Store `cfg:"store"`
	RedirectWhiteList []string    `cfg:"redirect_white_list"`

	client    *ok.Client `cfg:"-"`
	pathFixed PathFixed  `cfg:"-"`

	session         *session.Session   `cfg:"-"`
	store           *store.StoreCache  `cfg:"-"`
	statusTemplate  *template.Template `cfg:"-"`
	sdkContent      []byte             `cfg:"-"`
	sdkTypesContent []byte             `cfg:"-"`
}

type Path struct {
	Base string `cfg:"base"`
	// BaseURL for adding prefix like https://example.com
	BaseURL string `cfg:"base_url"`

	Code    string `cfg:"code"`
	Token   string `cfg:"token"`
	Passkey string `cfg:"passkey"`
	Methods string `cfg:"methods"`
	InfoUI  string `cfg:"info_ui"`
	Status  string `cfg:"status"`
}

type PathFixed struct {
	Code           string
	Methods        string
	MethodsDefault string
	InfoUI         string
	Token          string
	Passkey        string
	PasskeyEnroll  string
	Status         string
	Signup         string
	SignupVerify   string
	Reset          string
	ResetConfirm   string
	SDK            string
	SDKTypes       string
	Assets         string
}

type Request struct {
	InsecureSkipVerify bool `cfg:"insecure_skip_verify"`
}

// methodsGroup matches both the configured methods route and its canonical
// alias. An empty group denotes the ordinary unfiltered methods endpoint.
func (m *Login) methodsGroup(urlPath string) (string, bool) {
	urlPath = strings.TrimSuffix(urlPath, "/")
	for _, methodsPath := range []string{m.pathFixed.Methods, m.pathFixed.MethodsDefault} {
		methodsPath = strings.TrimSuffix(methodsPath, "/")
		if urlPath == methodsPath {
			return "", true
		}

		prefix := methodsPath + "/"
		if strings.HasPrefix(urlPath, prefix) {
			group := strings.TrimPrefix(urlPath, prefix)
			if group != "" && !strings.Contains(group, "/") {
				return group, true
			}
		}
	}

	return "", false
}

func (m *Login) Init() error {
	m.session = session.GlobalRegistry.Resolve(m.SessionMiddleware)
	if m.session == nil {
		return errors.New("session middleware not found")
	}

	return nil
}

func (m *Login) Middleware(ctx context.Context) (func(http.Handler) http.Handler, error) {
	if m.SessionMiddleware == "" {
		return nil, fmt.Errorf("session middleware is not set")
	}

	// /////////////////////////

	embedUIFunc, err := m.SetUI()
	if err != nil {
		return nil, err
	}

	m.UI.uiHandler = embedUIFunc(nil)

	if err := m.SetFiles(); err != nil {
		return nil, err
	}

	// /////////////////////////

	// set auth client
	client, err := ok.New(
		ok.WithDisableRetry(true),
		ok.WithInsecureSkipVerify(m.Request.InsecureSkipVerify),
		ok.WithLogger(slog.Default()),
	)
	if err != nil {
		return nil, fmt.Errorf("cannot create ok client: %w", err)
	}

	m.client = client

	// path settings
	m.Path.Base = path.Join("/", strings.TrimSuffix(m.Path.Base, "/"))

	if m.Path.Code != "" {
		m.pathFixed.Code = m.Path.Code
	} else {
		m.pathFixed.Code = path.Join(m.Path.Base, "auth/code")
	}
	if m.Path.Token != "" {
		m.pathFixed.Token = m.Path.Token
	} else {
		m.pathFixed.Token = path.Join(m.Path.Base, "auth/token")
	}

	if m.Path.Passkey != "" {
		m.pathFixed.Passkey = m.Path.Passkey
	} else {
		m.pathFixed.Passkey = path.Join(m.Path.Base, "auth/passkey")
	}
	m.pathFixed.PasskeyEnroll = path.Join(m.Path.Base, "auth/passkey/enrollment")

	if m.Path.Methods != "" {
		m.pathFixed.Methods = m.Path.Methods
	} else {
		m.pathFixed.Methods = path.Join(m.Path.Base, "auth/methods")
	}

	// the default methods route keeps answering when path.methods is
	// overridden: the embedded UI bundle always calls the default path.
	m.pathFixed.MethodsDefault = path.Join(m.Path.Base, "auth/methods")

	if m.Path.InfoUI != "" {
		m.pathFixed.InfoUI = m.Path.InfoUI
	} else {
		m.pathFixed.InfoUI = path.Join(m.Path.Base, "auth/info/ui")
	}

	if m.Path.Status != "" {
		m.pathFixed.Status = m.Path.Status
	} else {
		m.pathFixed.Status = path.Join(m.Path.Base, "auth/status")
	}

	// signup / password reset proxies to the auth middleware
	m.pathFixed.Signup = path.Join(m.Path.Base, "auth/signup")
	m.pathFixed.SignupVerify = path.Join(m.Path.Base, "auth/signup/verify")
	m.pathFixed.Reset = path.Join(m.Path.Base, "auth/reset")
	m.pathFixed.ResetConfirm = path.Join(m.Path.Base, "auth/reset/confirm")

	// login SDK module and type declarations for custom login pages;
	// SetSDK needs the fixed paths to inject the methods route override.
	m.pathFixed.SDK = path.Join(m.Path.Base, "auth/sdk.js")
	m.pathFixed.SDKTypes = path.Join(m.Path.Base, "auth/sdk.d.ts")

	if err := m.SetSDK(); err != nil {
		return nil, err
	}

	m.pathFixed.Assets = path.Join(m.Path.Base, "auth/assets")

	if err := m.setAssets(); err != nil {
		return nil, err
	}

	// state cookie settings
	if m.StateCookie.CookieName == "" {
		m.StateCookie.CookieName = "auth_state"
	}

	if m.StateCookie.MaxAge == 0 {
		m.StateCookie.MaxAge = 360
	}

	if m.StateCookie.Path == "" {
		m.StateCookie.Path = "/"
	}

	if m.StateCookie.SameSite == 0 {
		m.StateCookie.SameSite = http.SameSiteLaxMode
	}

	// success cookie settings
	m.SuccessCookie.CookieName = "auth_verify"

	if m.SuccessCookie.MaxAge == 0 {
		m.SuccessCookie.MaxAge = 60
	}

	if m.SuccessCookie.Path == "" {
		m.SuccessCookie.Path = "/"
	}

	if m.SuccessCookie.SameSite == 0 {
		m.SuccessCookie.SameSite = http.SameSiteLaxMode
	}

	// the login page SDK polls this cookie from JavaScript
	m.SuccessCookie.HttpOnly = auth.Bool(false)

	// /////////////////////////
	storeCache, err := m.Store.Init(ctx)
	if err != nil {
		return nil, err
	}

	registry.GlobalReg.OnStop(ctx, "login-store", storeCache.Close)

	m.store = storeCache

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isLogout, _ := tcontext.Get(r, "logout").(bool); isLogout {
				m.Logout(w, r)

				return
			}

			urlPath := r.URL.Path
			method := r.Method

			switch method {
			case http.MethodGet:
				if urlPath == m.pathFixed.PasskeyEnroll {
					m.PasskeyEnrollmentStatus(w, r)

					return
				}

				if group, ok := m.methodsGroup(urlPath); ok {
					if group == "" {
						m.Methods(w, r)
					} else {
						m.MethodsGroup(w, group)
					}

					return
				}

				if urlPath == m.pathFixed.SDK {
					m.SDKHandler(w, r)

					return
				}

				if urlPath == m.pathFixed.SDKTypes {
					m.SDKTypesHandler(w, r)

					return
				}

				if m.UI.assetsHandler != nil && strings.HasPrefix(urlPath, m.pathFixed.Assets+"/") {
					m.UI.assetsHandler.ServeHTTP(w, r)

					return
				}

				if strings.HasPrefix(urlPath, m.pathFixed.Code) {
					m.CodeFlow(w, r)

					return
				}

				if strings.HasPrefix(urlPath, m.pathFixed.InfoUI) {
					m.InformationUI(w, r)

					return
				}

				if strings.HasPrefix(urlPath, m.pathFixed.Status) {
					m.StatusHandler(w, r)

					return
				}

				customClaim, isLogged, err := m.session.IsLogged(w, r)
				// prompt=login (OIDC re-authentication) shows the login page
				// even with a valid session; the new login replaces it
				if isLogged && r.URL.Query().Get("prompt") != "login" {
					if responseType := r.URL.Query().Get("response_type"); responseType == "code" {
						m.AuthCodeReturn(w, r, customClaim)

						return
					}

					m.session.RedirectToMain(w, r)

					return
				}
				if err != nil && !session.IsUnavailable(err) {
					_ = m.session.DelToken(w, r)
				}

				if authInfo, _ := strconv.ParseBool(r.URL.Query().Get("auth_info")); authInfo {
					m.InformationUI(w, r)

					return
				}

				m.RemoveSuccess(w, "")

				if m.UI.ExternalFolder {
					next.ServeHTTP(w, r)

					return
				}

				m.UIHandler(w, r)

				return
			case http.MethodPost:
				if urlPath == m.pathFixed.PasskeyEnroll {
					m.PasskeyEnrollmentRegister(w, r)

					return
				}

				if strings.HasPrefix(urlPath, m.pathFixed.Token) {
					m.PasswordFlow(w, r)

					return
				}

				if strings.HasPrefix(urlPath, m.pathFixed.Passkey) {
					m.PasskeyFlow(w, r)

					return
				}

				// more specific prefixes first
				if strings.HasPrefix(urlPath, m.pathFixed.SignupVerify) {
					m.SignupFlow(w, r, session.SignupActionVerify)

					return
				}

				if strings.HasPrefix(urlPath, m.pathFixed.Signup) {
					m.SignupFlow(w, r, session.SignupActionSignup)

					return
				}

				if strings.HasPrefix(urlPath, m.pathFixed.ResetConfirm) {
					m.SignupFlow(w, r, session.SignupActionResetConfirm)

					return
				}

				if strings.HasPrefix(urlPath, m.pathFixed.Reset) {
					m.SignupFlow(w, r, session.SignupActionReset)

					return
				}
			}

			// not found
			writeError(w, http.StatusNotFound, http.StatusText(http.StatusNotFound))
		})
	}, nil
}
