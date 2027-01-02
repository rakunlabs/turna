package login

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/folder"
)

const (
	layoutCenter = "center"
	layoutSplit  = "split"

	themeSystem = "system"
	themeLight  = "light"
	themeDark   = "dark"
)

// cssValueRegex guards the free-form values written into the style element,
// a stray `;` or `}` would silently break every rule after it.
var cssValueRegex = regexp.MustCompile(`^[^;{}<>\\]*$`)

// UI customizes the embedded login page. Logo, Favicon, Background and
// Stylesheet accept a URL (`https://`, `data:` or starting with `/`) or a
// file name inside AssetsFolder.
type UI struct {
	// ExternalFolder forwards page requests to the next middleware, the
	// other fields only apply to the embedded page.
	ExternalFolder bool `cfg:"external_folder"`

	// AssetsFolder is a local folder served publicly at {base}/auth/assets/.
	AssetsFolder string `cfg:"assets_folder"`

	Logo string `cfg:"logo"`
	// LogoDark replaces Logo in the dark theme.
	LogoDark string `cfg:"logo_dark"`
	Favicon  string `cfg:"favicon"`
	// Background image of the page, or of the side panel in the split layout.
	Background string `cfg:"background"`

	// Layout is center (default) or split.
	Layout string `cfg:"layout"`
	// Theme is the initial theme: system (default), light or dark.
	Theme string `cfg:"theme"`
	// DisableThemeSwitch hides the theme button and always uses Theme.
	DisableThemeSwitch bool `cfg:"disable_theme_switch"`

	Colors Colors `cfg:"colors"`
	// Radius is the corner radius of the card, any CSS length.
	Radius string `cfg:"radius"`
	// FontFamily is a CSS font-family list.
	FontFamily string `cfg:"font_family"`

	// Subtitle is shown under the title of the sign-in view.
	Subtitle string `cfg:"subtitle"`
	// Lang is the language of the page, or the fallback when none of
	// Languages matches the visitor. Default is en.
	Lang string `cfg:"lang"`
	// Languages a visitor can use, `*` adds every built-in language. Empty
	// keeps the page in Lang.
	Languages []string `cfg:"languages"`
	// DisableLanguageSwitch hides the language menu and ignores a language
	// chosen in it before; the page still follows the URL and the browser.
	DisableLanguageSwitch bool `cfg:"disable_language_switch"`
	// Translations by language tag.
	Translations map[string]Translation `cfg:"translations"`
	// Texts overrides page texts of Lang by key.
	Texts map[string]string `cfg:"texts"`
	// Links are shown at the bottom of the card.
	Links []UILink `cfg:"links"`

	// Stylesheet is loaded after the built-in styles.
	Stylesheet string `cfg:"stylesheet"`
	// CSS is inline CSS added after Stylesheet.
	CSS string `cfg:"css"`

	uiHandler     http.Handler `cfg:"-"`
	assetsHandler http.Handler `cfg:"-"`
}

type UILink struct {
	Text string `cfg:"text" json:"text"`
	URL  string `cfg:"url"  json:"url"`
}

// uiPageConfig is read by the embedded page from the turna-ui script element.
type uiPageConfig struct {
	Logo     string   `json:"logo,omitempty"`
	LogoDark string   `json:"logo_dark,omitempty"`
	Layout   string   `json:"layout"`
	Subtitle string   `json:"subtitle,omitempty"`
	Links    []UILink `json:"links,omitempty"`

	Lang         string                 `json:"lang"`
	Languages    []string               `json:"languages"`
	LanguageLock bool                   `json:"language_lock,omitempty"`
	Translations map[string]Translation `json:"translations,omitempty"`
}

// asset resolves a configured reference to a URL usable from the login page.
func (u *UI) asset(field, ref string) (string, error) {
	if ref == "" {
		return "", nil
	}

	if strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "data:") || strings.Contains(ref, "://") {
		return ref, nil
	}

	if u.AssetsFolder == "" {
		return "", fmt.Errorf("ui.%s: file %q needs ui.assets_folder", field, ref)
	}

	name := strings.TrimPrefix(path.Clean("/"+ref), "/")

	if _, err := os.Stat(filepath.Join(u.AssetsFolder, filepath.FromSlash(name))); err != nil {
		slog.Warn("login ui asset is not readable", "field", "ui."+field, "err", err.Error())
	}

	// relative to the page, so it also works behind a path-rewriting proxy
	return "./auth/assets/" + (&url.URL{Path: name}).EscapedPath(), nil
}

// customizeIndex applies the configuration to the built index.html.
func (m *Login) customizeIndex(index []byte) ([]byte, error) {
	u := &m.UI

	layout := u.Layout
	switch layout {
	case "":
		layout = layoutCenter
	case layoutCenter, layoutSplit:
	default:
		return nil, fmt.Errorf("ui.layout: unsupported value %q, use %q or %q", layout, layoutCenter, layoutSplit)
	}

	theme := u.Theme
	switch theme {
	case "":
		theme = themeSystem
	case themeSystem, themeLight, themeDark:
	default:
		return nil, fmt.Errorf("ui.theme: unsupported value %q, use %q, %q or %q", theme, themeSystem, themeLight, themeDark)
	}

	refs := map[string]string{
		"logo":       u.Logo,
		"logo_dark":  u.LogoDark,
		"favicon":    u.Favicon,
		"background": u.Background,
		"stylesheet": u.Stylesheet,
	}
	for field, ref := range refs {
		resolved, err := u.asset(field, ref)
		if err != nil {
			return nil, err
		}

		refs[field] = resolved
	}

	style, err := u.style(layout, refs["background"])
	if err != nil {
		return nil, err
	}

	lang, languages, translations, err := u.languages()
	if err != nil {
		return nil, err
	}

	// json.Marshal escapes <, > and &, so the script element cannot be closed
	page, err := json.Marshal(uiPageConfig{
		Logo:     refs["logo"],
		LogoDark: refs["logo_dark"],
		Layout:   layout,
		Subtitle: u.Subtitle,
		Links:    u.Links,

		Lang:         lang,
		Languages:    languages,
		LanguageLock: u.DisableLanguageSwitch,
		Translations: translations,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot marshal ui config: %w", err)
	}

	htmlTag := `<html lang="` + html.EscapeString(lang) + `" data-theme="` + theme + `"`
	if u.DisableThemeSwitch {
		htmlTag += ` data-theme-lock`
	}
	htmlTag += `>`

	var head strings.Builder
	head.WriteString(`<script type="application/json" id="turna-ui">`)
	head.Write(page)
	head.WriteString(`</script>`)
	if style != "" {
		head.WriteString(`<style>` + style + `</style>`)
	}
	if refs["stylesheet"] != "" {
		head.WriteString(`<link rel="stylesheet" href="` + html.EscapeString(refs["stylesheet"]) + `"/>`)
	}
	if u.CSS != "" {
		head.WriteString(`<style>` + strings.ReplaceAll(u.CSS, "</", `<\/`) + `</style>`)
	}
	head.WriteString(`</head>`)

	replaces := [][2]string{
		{`<html lang="en">`, htmlTag},
		{`<title>Login</title>`, `<title>` + html.EscapeString(m.Info.value().Title) + `</title>`},
		{`</head>`, head.String()},
	}
	if refs["favicon"] != "" {
		replaces = append(replaces, [2]string{
			`<link rel="icon" type="image/svg+xml" href="./logo.svg" />`,
			`<link rel="icon" href="` + html.EscapeString(refs["favicon"]) + `"/>`,
		})
	}

	for _, v := range replaces {
		if !bytes.Contains(index, []byte(v[0])) {
			return nil, fmt.Errorf("embedded login page has no %s", v[0])
		}

		index = bytes.Replace(index, []byte(v[0]), []byte(v[1]), 1)
	}

	return index, nil
}

// style returns the CSS generated from the structured fields.
func (u *UI) style(layout, background string) (string, error) {
	light, dark, err := u.Colors.tokens()
	if err != nil {
		return "", err
	}

	for _, v := range [][3]string{
		{"radius", "--radius", u.Radius},
		{"font_family", "--font-sans", u.FontFamily},
	} {
		if v[2] == "" {
			continue
		}
		if !cssValueRegex.MatchString(v[2]) {
			return "", fmt.Errorf("ui.%s: invalid css value %q", v[0], v[2])
		}

		light += v[1] + ":" + v[2] + ";"
	}

	var css strings.Builder
	if light != "" {
		css.WriteString(":root{" + light + "}")
	}
	if dark != "" {
		css.WriteString("html.dark{" + dark + "}")
	}

	if background != "" {
		selector := ".login-page"
		if layout == layoutSplit {
			selector = ".login-panel"
		}

		escaped := strings.NewReplacer(`"`, "%22", `\`, "%5C", "<", "%3C", "\n", "", "\r", "").Replace(background)
		css.WriteString(selector + `{background-image:url("` + escaped + `");background-position:center;background-size:cover;background-repeat:no-repeat}`)
	}

	return css.String(), nil
}

// setAssets prepares the handler of the {base}/auth/assets/ route.
func (m *Login) setAssets() error {
	if m.UI.AssetsFolder == "" {
		return nil
	}

	assets := folder.Folder{
		Path:       m.UI.AssetsFolder,
		PrefixPath: m.pathFixed.Assets,
		CacheRegex: []*folder.RegexCacheStore{
			{
				// files keep their name when they are replaced
				Regex:        `.*`,
				CacheControl: "no-cache",
			},
		},
	}

	middleware, err := assets.Middleware()
	if err != nil {
		return fmt.Errorf("ui.assets_folder: %w", err)
	}

	m.UI.assetsHandler = middleware(nil)

	return nil
}

// customIndexContent swaps the embedded index.html with the customized one.
func customIndexContent(index []byte) func(*http.Request, string, io.ReadSeeker) io.ReadSeeker {
	return func(_ *http.Request, name string, content io.ReadSeeker) io.ReadSeeker {
		if name != "index.html" {
			return content
		}

		return bytes.NewReader(index)
	}
}
