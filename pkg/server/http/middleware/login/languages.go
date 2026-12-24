package login

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// builtinLanguages have a file in _ui/src/locales, in the order of the menu.
var builtinLanguages = []string{
	"en", "de", "es", "fr", "it", "nl", "pl", "pt-BR", "tr", "ru", "zh-CN", "zh-TW", "ja", "ko",
}

const (
	defaultLanguage = "en"
	allLanguages    = "*"
)

var languageRegex = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// Translation adds a language or changes a built-in one.
type Translation struct {
	// Name of the language in the menu, in the language itself.
	Name string `cfg:"name" json:"name,omitempty"`
	// Title and Subtitle default to info.title and ui.subtitle.
	Title    string            `cfg:"title"    json:"title,omitempty"`
	Subtitle string            `cfg:"subtitle" json:"subtitle,omitempty"`
	Texts    map[string]string `cfg:"texts"    json:"texts,omitempty"`
}

// canonicalLanguage validates a language tag and returns the spelling of the
// built-in language when there is one.
func canonicalLanguage(tag string) (string, bool, error) {
	if !languageRegex.MatchString(tag) {
		return "", false, fmt.Errorf("invalid language %q, use a tag like en or pt-BR", tag)
	}

	for _, builtin := range builtinLanguages {
		if strings.EqualFold(builtin, tag) {
			return builtin, true, nil
		}
	}

	return tag, false, nil
}

// languages returns the default language, the selectable languages and their
// translations. Without ui.languages only the default one is available.
func (u *UI) languages() (string, []string, map[string]Translation, error) {
	translations := make(map[string]Translation, len(u.Translations)+1)
	for tag, translation := range u.Translations {
		code, _, err := canonicalLanguage(tag)
		if err != nil {
			return "", nil, nil, fmt.Errorf("ui.translations: %w", err)
		}

		translations[code] = translation
	}

	resolve := func(field, tag string) (string, error) {
		code, builtin, err := canonicalLanguage(tag)
		if err != nil {
			return "", fmt.Errorf("ui.%s: %w", field, err)
		}

		if _, ok := translations[code]; !ok && !builtin && len(u.Texts) == 0 {
			return "", fmt.Errorf("ui.%s: %q is not built in, add it to ui.translations", field, tag)
		}

		return code, nil
	}

	var codes []string
	add := func(code string) {
		if !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}

	for _, tag := range u.Languages {
		if tag == allLanguages {
			for _, code := range builtinLanguages {
				add(code)
			}
			for _, code := range slices.Sorted(maps.Keys(translations)) {
				add(code)
			}

			continue
		}

		code, err := resolve("languages", tag)
		if err != nil {
			return "", nil, nil, err
		}

		add(code)
	}

	lang := defaultLanguage
	if u.Lang != "" {
		code, err := resolve("lang", u.Lang)
		if err != nil {
			return "", nil, nil, err
		}

		lang = code
	} else if len(codes) > 0 && !slices.Contains(codes, defaultLanguage) {
		lang = codes[0]
	}

	if len(codes) == 0 {
		codes = []string{lang}
	} else if !slices.Contains(codes, lang) {
		return "", nil, nil, fmt.Errorf("ui.lang: %q is not in ui.languages", lang)
	}

	// ui.texts is the short form of the default language's texts
	if len(u.Texts) > 0 {
		translation := translations[lang]
		texts := maps.Clone(u.Texts)
		maps.Copy(texts, translation.Texts)
		translation.Texts = texts
		translations[lang] = translation
	}

	maps.DeleteFunc(translations, func(code string, _ Translation) bool {
		return !slices.Contains(codes, code)
	})

	return lang, codes, translations, nil
}
