package login

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// englishFallback keys show the more detailed server message in English.
var englishFallback = []string{"error_too_many_requests"}

func readLocale(t *testing.T, file string) map[string]string {
	t.Helper()

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	var texts map[string]string
	if err := json.Unmarshal(data, &texts); err != nil {
		t.Fatalf("%s: %v", file, err)
	}

	return texts
}

func TestLocalesAreComplete(t *testing.T) {
	files, err := filepath.Glob("_ui/src/locales/*.json")
	if err != nil {
		t.Fatal(err)
	}

	var codes []string
	for _, file := range files {
		codes = append(codes, strings.TrimSuffix(filepath.Base(file), ".json"))
	}
	if got, want := slices.Sorted(slices.Values(codes)), slices.Sorted(slices.Values(builtinLanguages)); !slices.Equal(got, want) {
		t.Fatalf("locale files = %v, builtinLanguages = %v", got, want)
	}

	placeholder := regexp.MustCompile(`\{\w+\}`)
	english := readLocale(t, "_ui/src/locales/en.json")

	for i, file := range files {
		texts := readLocale(t, file)

		for key, text := range english {
			translated := texts[key]
			if strings.TrimSpace(translated) == "" {
				t.Errorf("%s: %s is missing", codes[i], key)
			}

			want, got := placeholder.FindAllString(text, -1), placeholder.FindAllString(translated, -1)
			slices.Sort(want)
			slices.Sort(got)
			if !slices.Equal(want, got) {
				t.Errorf("%s: %s has placeholders %v, want %v", codes[i], key, got, want)
			}
		}

		for key := range texts {
			if _, ok := english[key]; !ok && !slices.Contains(englishFallback, key) {
				t.Errorf("%s: unknown key %s", codes[i], key)
			}
		}
	}
}

func TestLanguages(t *testing.T) {
	for name, tt := range map[string]struct {
		ui    UI
		lang  string
		codes []string
		err   string
	}{
		"default":          {lang: "en", codes: []string{"en"}},
		"single":           {ui: UI{Lang: "TR"}, lang: "tr", codes: []string{"tr"}},
		"list":             {ui: UI{Languages: []string{"de", "en", "de", "pt-br"}}, lang: "en", codes: []string{"de", "en", "pt-BR"}},
		"first is default": {ui: UI{Languages: []string{"nl", "fr"}}, lang: "nl", codes: []string{"nl", "fr"}},
		"all": {
			ui:   UI{Languages: []string{"*"}, Translations: map[string]Translation{"sv": {}, "tr": {}}},
			lang: "en", codes: append(slices.Clone(builtinLanguages), "sv"),
		},
		"single custom":      {ui: UI{Lang: "sv", Texts: map[string]string{"sign_in": "Logga in"}}, lang: "sv", codes: []string{"sv"}},
		"unknown":            {ui: UI{Languages: []string{"en", "sv"}}, err: "ui.languages"},
		"invalid":            {ui: UI{Languages: []string{"../en"}}, err: "ui.languages"},
		"lang not listed":    {ui: UI{Lang: "tr", Languages: []string{"en"}}, err: "ui.lang"},
		"invalid translated": {ui: UI{Translations: map[string]Translation{"e": {}}}, err: "ui.translations"},
	} {
		t.Run(name, func(t *testing.T) {
			lang, codes, _, err := tt.ui.languages()
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("error = %v, want it to name %s", err, tt.err)
				}

				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if lang != tt.lang || !slices.Equal(codes, tt.codes) {
				t.Fatalf("languages = %s %v, want %s %v", lang, codes, tt.lang, tt.codes)
			}
		})
	}
}

func TestDefaultLanguageTexts(t *testing.T) {
	ui := UI{
		Lang:      "tr",
		Languages: []string{"en", "tr"},
		Texts:     map[string]string{"sign_in": "a", "email": "b"},
		Translations: map[string]Translation{
			"tr": {Title: "Portal", Texts: map[string]string{"sign_in": "c"}},
			"de": {Title: "unused"},
		},
	}

	_, _, translations, err := ui.languages()
	if err != nil {
		t.Fatal(err)
	}

	got := translations["tr"]
	if got.Title != "Portal" || got.Texts["sign_in"] != "c" || got.Texts["email"] != "b" || len(translations) != 1 {
		t.Fatalf("translations = %+v", translations)
	}
	if ui.Texts["sign_in"] != "a" {
		t.Fatal("the configuration was modified")
	}
}
