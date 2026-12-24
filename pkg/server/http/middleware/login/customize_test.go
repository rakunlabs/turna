package login

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/session"
	"github.com/rakunlabs/turna/pkg/server/http/middleware/session/store"
)

func uiHandler(t *testing.T, m *Login) http.Handler {
	t.Helper()

	m.Path.Base = "/login/"
	m.SessionMiddleware = "unused"
	m.session = &session.Session{
		Provider: map[string]session.Provider{},
		Store: session.Store{
			Active: "file",
			File:   &store.File{Path: t.TempDir(), SessionKey: "test"},
		},
	}
	if err := m.session.Init(t.Context(), "login-ui-test"); err != nil {
		t.Fatalf("session Init: %v", err)
	}

	middleware, err := m.Middleware(t.Context())
	if err != nil {
		t.Fatalf("Middleware: %v", err)
	}

	return middleware(http.NotFoundHandler())
}

func get(handler http.Handler, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, target, nil))

	return w
}

func TestCustomizedPage(t *testing.T) {
	assets := t.TempDir()
	if err := os.WriteFile(filepath.Join(assets, "my logo.svg"), []byte("<svg/>"), 0o600); err != nil {
		t.Fatal(err)
	}

	handler := uiHandler(t, &Login{
		Info: Info{Title: "Acme <Portal>"},
		UI: UI{
			AssetsFolder:          assets,
			Logo:                  "my logo.svg",
			Favicon:               "https://example.com/icon.png",
			Background:            `/bg.png")}</style>`,
			Layout:                "split",
			Theme:                 "dark",
			DisableThemeSwitch:    true,
			DisableLanguageSwitch: true,
			Colors:                Colors{Light: Palette{Primary: "#0a7"}},
			Radius:                "0",
			Lang:                  "tr",
			Texts:                 map[string]string{"sign_in": "</script><b>"},
			CSS:                   `.a::after{content:"</style>"}`,
		},
	})

	w := get(handler, "/login/")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", w.Code, w.Body.String())
	}

	body := w.Body.String()
	for _, want := range []string{
		`<html lang="tr" data-theme="dark" data-theme-lock>`,
		`<title>Acme &lt;Portal&gt;</title>`,
		`<link rel="icon" href="https://example.com/icon.png"/>`,
		`"logo":"./auth/assets/my%20logo.svg"`,
		`"layout":"split"`,
		`"language_lock":true`,
		`--brand:0 170 119;`,
		`--radius:0;`,
		`.login-panel{background-image:url("/bg.png%22)}%3C/style>")`,
		`.a::after{content:"<\/style>"}`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page has no %s\n%s", want, body)
		}
	}
	if strings.Contains(body, "</script><b>") {
		t.Error("texts can close the config script element")
	}

	w = get(handler, "/login/auth/assets/my%20logo.svg")
	if w.Code != http.StatusOK || w.Body.String() != "<svg/>" {
		t.Errorf("asset = %d %q", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("asset Cache-Control = %q", got)
	}

	for _, target := range []string{"/login/auth/assets/", "/login/auth/assets/missing.svg", "/login/auth/assets/../../../customize.go"} {
		if w := get(handler, target); strings.Contains(w.Body.String(), "package login") || strings.Contains(w.Body.String(), "my logo") {
			t.Errorf("%s leaks content: %s", target, w.Body.String())
		}
	}
}

func TestInvalidUI(t *testing.T) {
	for want, ui := range map[string]UI{
		"ui.layout":              {Layout: "left"},
		"ui.theme":               {Theme: "blue"},
		"ui.radius":              {Radius: "1px;}"},
		"ui.logo":                {Logo: "logo.svg"},
		"ui.colors.dark.primary": {Colors: Colors{Dark: Palette{Primary: "red"}}},
		"ui.colors.light.text":   {Colors: Colors{Light: Palette{Text: "#12345"}}},
	} {
		m := &Login{UI: ui}
		if _, err := m.SetUI(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want it to name %s", err, want)
		}
	}
}

func TestDerivedColors(t *testing.T) {
	for _, value := range []string{"#ffd400", "#0a7", "#111111", "#ffffff", "#5b21b6"} {
		primary, err := parseColor(value)
		if err != nil {
			t.Fatal(err)
		}

		if got := primary.readableOn(white, black).contrast(white); got < 4.5 {
			t.Errorf("%s link contrast on light = %.2f", value, got)
		}
		if got := primary.readableOn(darkSurface, white).contrast(darkSurface); got < 4.5 {
			t.Errorf("%s link contrast on dark = %.2f", value, got)
		}
	}

	light, dark, err := Colors{Light: Palette{Primary: "#ffd400", Link: "#123456"}}.tokens()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(light, "--brand-on:17 24 39;") || !strings.Contains(light, "--brand-link:18 52 86;") {
		t.Errorf("light = %s", light)
	}
	if !strings.Contains(dark, "--brand:255 212 0;") {
		t.Errorf("dark does not inherit the light primary: %s", dark)
	}

	if light, dark, err := (Colors{}).tokens(); err != nil || light != "" || dark != "" {
		t.Errorf("empty colors = %q %q %v", light, dark, err)
	}
}
