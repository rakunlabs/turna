package auth

import (
	"embed"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rakunlabs/turna/pkg/server/http/middleware/auth/data"
	"golang.org/x/text/language"
)

// mailKind prefixes the texts of a mail in the files of mails/.
type mailKind string

const (
	mailKindCode   mailKind = "code"
	mailKindMagic  mailKind = "magic"
	mailKindVerify mailKind = "verify"
	mailKindReset  mailKind = "reset"
)

const (
	defaultMailLanguage = "en"
	// localeKey is the user detail with the preferred language, also released
	// as the OIDC locale claim.
	localeKey = "locale"
	// maxLanguageTag bounds the tag of public requests before it is parsed.
	maxLanguageTag = 35
)

//go:embed mails/*.json
var mailFS embed.FS

// builtinMails has the texts of the built-in mails by language.
var builtinMails = mustLoadMails()

func mustLoadMails() map[string]map[string]string {
	files, err := mailFS.ReadDir("mails")
	if err != nil {
		panic(err)
	}

	mails := make(map[string]map[string]string, len(files))
	for _, file := range files {
		raw, err := mailFS.ReadFile(path.Join("mails", file.Name()))
		if err != nil {
			panic(err)
		}

		var texts map[string]string
		if err := json.Unmarshal(raw, &texts); err != nil {
			panic(fmt.Errorf("mails/%s: %w", file.Name(), err))
		}

		mails[strings.TrimSuffix(file.Name(), ".json")] = texts
	}

	return mails
}

// mailTemplate is a pair of Go text/template sources; empty means not set.
type mailTemplate struct {
	subject string
	body    string
}

func (t mailTemplate) empty() bool {
	return strings.TrimSpace(t.subject) == "" && strings.TrimSpace(t.body) == ""
}

func (t mailTemplate) or(fallback mailTemplate) mailTemplate {
	if strings.TrimSpace(t.subject) == "" {
		t.subject = fallback.subject
	}
	if strings.TrimSpace(t.body) == "" {
		t.body = fallback.body
	}

	return t
}

func builtinMail(kind mailKind, lang string) mailTemplate {
	texts := builtinMails[lang]

	return mailTemplate{subject: texts[string(kind)+"_subject"], body: texts[string(kind)+"_body"]}
}

// mailTemplates are the configured templates of one mail.
type mailTemplates struct {
	kind mailKind
	// base applies to every language without a translation.
	base         mailTemplate
	translations map[string]mailTemplate
	// language is the one of base, and of requests without a known language.
	language string
}

// matchLanguage returns the closest available language, like zh-TW for zh-HK,
// or an empty string.
func (t mailTemplates) matchLanguage(tag string) string {
	if tag == "" || len(tag) > maxLanguageTag {
		return ""
	}

	wanted, err := language.Parse(tag)
	if err != nil {
		return ""
	}

	codes := slices.Sorted(maps.Keys(builtinMails))
	for _, code := range slices.Sorted(maps.Keys(t.translations)) {
		if _, ok := builtinMails[code]; !ok {
			codes = append(codes, code)
		}
	}

	tags := make([]language.Tag, 0, len(codes))
	for _, code := range codes {
		tags = append(tags, language.Make(code))
	}

	_, index, confidence := language.NewMatcher(tags).Match(wanted)
	if confidence < language.High {
		return ""
	}

	return codes[index]
}

// userLanguage prefers the locale of the account over the language of the
// request, which anyone can send for an address.
func (t mailTemplates) userLanguage(user *data.UserExtended, lang string) string {
	if user != nil {
		if locale, _ := user.Details[localeKey].(string); t.matchLanguage(locale) != "" {
			return locale
		}
	}

	return lang
}

// canonicalLocale returns the BCP 47 spelling of a tag, or an empty string.
func canonicalLocale(tag string) string {
	if tag == "" || len(tag) > maxLanguageTag {
		return ""
	}

	parsed, err := language.Parse(tag)
	if err != nil || parsed == language.Und {
		return ""
	}

	return parsed.String()
}

// resolve returns the templates for the requested language and the language
// they are written in. A customized base wins over the built-in texts of
// other languages, so an operator's own mail is never replaced by ours.
func (t mailTemplates) resolve(lang string) (mailTemplate, string) {
	fallback := t.matchLanguage(t.language)
	if fallback == "" {
		fallback = defaultMailLanguage
	}

	code := t.matchLanguage(lang)
	if code == "" {
		code = fallback
	}

	base := t.base.or(builtinMail(t.kind, fallback)).or(builtinMail(t.kind, defaultMailLanguage))

	translated := t.translations[code]
	if translated.empty() {
		if _, ok := builtinMails[code]; !ok || !t.base.empty() {
			return base, fallback
		}
	}

	return translated.or(builtinMail(t.kind, code)).or(base), code
}

// render resolves the language and renders the mail. It fills the language
// dependent fields of the template data.
func (t mailTemplates) render(lang string, lifetime time.Duration, data EmailTemplateData) (emailMessage, error) {
	tpl, code := t.resolve(lang)

	data.Lang = code
	data.ExpiresIn = lifetime.String()
	data.ExpiresText = expiresText(lifetime, code)

	subject, err := renderEmailTemplate("subject", tpl.subject, data)
	if err != nil {
		return emailMessage{}, fmt.Errorf("render subject: %w", err)
	}

	subject = cleanEmailSubject(subject)
	if subject == "" {
		subject = builtinMail(t.kind, code).or(builtinMail(t.kind, defaultMailLanguage)).subject
	}

	body, err := renderEmailTemplate("body", tpl.body, data)
	if err != nil {
		return emailMessage{}, fmt.Errorf("render body: %w", err)
	}

	return emailMessage{Subject: subject, Body: body, MagicLink: data.MagicLink, Data: data}, nil
}

// validate renders every configured variant with sample data, so broken
// templates are rejected at save time.
func (t mailTemplates) validate(lifetime time.Duration, sample EmailTemplateData) error {
	if t.language != "" && t.matchLanguage(t.language) == "" {
		return fmt.Errorf("language %q has no mail texts", t.language)
	}

	if _, err := t.render("", lifetime, sample); err != nil {
		return err
	}

	for code := range t.translations {
		if _, err := language.Parse(code); err != nil || len(code) > maxLanguageTag {
			return fmt.Errorf("translations: invalid language %q", code)
		}

		if _, err := t.render(code, lifetime, sample); err != nil {
			return fmt.Errorf("translations.%s: %w", code, err)
		}
	}

	return nil
}

// expiresText writes a lifetime in the language of the mail. The texts use
// unit forms that do not change with the number.
func expiresText(lifetime time.Duration, lang string) string {
	if lifetime < time.Minute || lifetime%time.Minute != 0 {
		return lifetime.String()
	}

	texts, ok := builtinMails[lang]
	if !ok {
		texts = builtinMails[defaultMailLanguage]
	}

	var parts []string
	for _, unit := range []struct {
		key   string
		count int64
	}{
		{"hours", int64(lifetime / time.Hour)},
		{"minutes", int64(lifetime % time.Hour / time.Minute)},
	} {
		if unit.count > 0 {
			parts = append(parts, strings.ReplaceAll(texts[unit.key], "{n}", strconv.FormatInt(unit.count, 10)))
		}
	}

	return strings.Join(parts, " ")
}

func (e EmailSettings) codeMail() mailTemplates {
	translations := make(map[string]mailTemplate, len(e.Translations))
	for code, v := range e.Translations {
		translations[code] = mailTemplate{subject: v.Subject, body: v.BodyTemplate}
	}

	return mailTemplates{
		kind:         mailKindCode,
		base:         mailTemplate{subject: e.Subject, body: e.BodyTemplate},
		translations: translations,
		language:     e.Language,
	}
}

func (e EmailSettings) magicMail() mailTemplates {
	translations := make(map[string]mailTemplate, len(e.Translations))
	for code, v := range e.Translations {
		translations[code] = mailTemplate{subject: v.MagicLinkSubject, body: v.MagicLinkBodyTemplate}
	}

	return mailTemplates{
		kind:         mailKindMagic,
		base:         mailTemplate{subject: e.MagicLinkSubject, body: e.MagicLinkBodyTemplate},
		translations: translations,
		language:     e.Language,
	}
}

// verifyMail takes the default language of the email settings.
func (s SignupSettings) verifyMail(defaultLanguage string) mailTemplates {
	translations := make(map[string]mailTemplate, len(s.Translations))
	for code, v := range s.Translations {
		translations[code] = mailTemplate{subject: v.VerifySubject, body: v.VerifyBodyTemplate}
	}

	return mailTemplates{
		kind:         mailKindVerify,
		base:         mailTemplate{subject: s.VerifySubject, body: s.VerifyBodyTemplate},
		translations: translations,
		language:     defaultLanguage,
	}
}

// resetMail takes the default language of the email settings.
func (s SignupSettings) resetMail(defaultLanguage string) mailTemplates {
	translations := make(map[string]mailTemplate, len(s.Translations))
	for code, v := range s.Translations {
		translations[code] = mailTemplate{subject: v.ResetSubject, body: v.ResetBodyTemplate}
	}

	return mailTemplates{
		kind:         mailKindReset,
		base:         mailTemplate{subject: s.ResetSubject, body: s.ResetBodyTemplate},
		translations: translations,
		language:     defaultLanguage,
	}
}
