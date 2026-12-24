package auth

import (
	"encoding/json"
	"io"
	"maps"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBuiltinMailsAreComplete(t *testing.T) {
	keys := slices.Sorted(maps.Keys(builtinMails[defaultMailLanguage]))

	for lang, texts := range builtinMails {
		if got := slices.Sorted(maps.Keys(texts)); !slices.Equal(got, keys) {
			t.Errorf("%s keys = %v, want %v", lang, got, keys)
		}

		for _, templates := range []mailTemplates{
			EmailSettings{}.codeMail(), EmailSettings{}.magicMail(),
			SignupSettings{}.verifyMail(""), SignupSettings{}.resetMail(""),
		} {
			for _, link := range []string{"", "https://example.com/?code=c0de"} {
				// login mails have a template of their own for the link
				if (templates.kind == mailKindMagic && link == "") || (templates.kind == mailKindCode && link != "") {
					continue
				}

				message, err := templates.render(lang, time.Hour, EmailTemplateData{Code: "c0de", MagicLink: link})
				if err != nil {
					t.Fatalf("%s %s: %v", lang, templates.kind, err)
				}
				if message.Data.Lang != lang || message.Subject != texts[string(templates.kind)+"_subject"] {
					t.Errorf("%s %s = %q in %s", lang, templates.kind, message.Subject, message.Data.Lang)
				}
				for _, want := range []string{"c0de", link, expiresText(time.Hour, lang)} {
					if !strings.Contains(message.Body, want) {
						t.Errorf("%s %s has no %q: %s", lang, templates.kind, want, message.Body)
					}
				}
			}
		}
	}
}

func TestAccountPageLocalesAreComplete(t *testing.T) {
	read := func(lang string) map[string]string {
		t.Helper()

		raw, err := os.ReadFile("_ui/src/locales/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}

		var texts map[string]string
		if err := json.Unmarshal(raw, &texts); err != nil {
			t.Fatalf("%s: %v", lang, err)
		}

		return texts
	}

	placeholders := regexp.MustCompile(`\{\w+\}`)
	english := read(defaultMailLanguage)

	for lang := range builtinMails {
		texts := read(lang)
		if len(texts) != len(english) {
			t.Errorf("%s has %d texts, want %d", lang, len(texts), len(english))
		}

		for key, text := range english {
			want, got := placeholders.FindAllString(text, -1), placeholders.FindAllString(texts[key], -1)
			slices.Sort(want)
			slices.Sort(got)
			if strings.TrimSpace(texts[key]) == "" || !slices.Equal(want, got) {
				t.Errorf("%s: %s = %q", lang, key, texts[key])
			}
		}
	}
}

func TestMailLanguage(t *testing.T) {
	custom := SignupSettings{VerifySubject: "Welcome to Acme"}
	translated := SignupSettings{
		VerifySubject: "Welcome to Acme",
		Translations: map[string]SignupTranslation{
			"tr": {VerifySubject: "Acme'ye hoş geldiniz"},
			"sv": {VerifySubject: "Välkommen"},
		},
	}

	for name, tt := range map[string]struct {
		settings    SignupSettings
		language    string
		lang        string
		subject     string
		wantLang    string
		bodyHasText string
	}{
		"no language":           {subject: "Verify your email", wantLang: "en"},
		"requested":             {lang: "tr", subject: "E-postanızı doğrulayın", wantLang: "tr"},
		"region":                {lang: "tr-TR", subject: "E-postanızı doğrulayın", wantLang: "tr"},
		"traditional chinese":   {lang: "zh-HK", subject: "驗證您的電子郵件", wantLang: "zh-TW"},
		"portugal":              {lang: "pt-PT", subject: "Verifique seu e-mail", wantLang: "pt-BR"},
		"unknown":               {lang: "ar", subject: "Verify your email", wantLang: "en"},
		"invalid":               {lang: "../../etc", subject: "Verify your email", wantLang: "en"},
		"too long":              {lang: "tr-" + strings.Repeat("a", 5000), subject: "Verify your email", wantLang: "en"},
		"default language":      {language: "de", subject: "Bestätigen Sie Ihre E-Mail-Adresse", wantLang: "de"},
		"custom stays":          {settings: custom, lang: "tr", subject: "Welcome to Acme", wantLang: "en", bodyHasText: "verification code"},
		"custom translated":     {settings: translated, lang: "tr", subject: "Acme'ye hoş geldiniz", wantLang: "tr", bodyHasText: "Doğrulama kodunuz"},
		"custom not translated": {settings: translated, lang: "de", subject: "Welcome to Acme", wantLang: "en"},
		"added language":        {settings: translated, lang: "sv-SE", subject: "Välkommen", wantLang: "sv", bodyHasText: "verification code"},
	} {
		t.Run(name, func(t *testing.T) {
			message, err := tt.settings.verifyMail(tt.language).render(tt.lang, time.Hour, EmailTemplateData{Code: "c0de"})
			if err != nil {
				t.Fatal(err)
			}
			if message.Subject != tt.subject || message.Data.Lang != tt.wantLang || !strings.Contains(message.Body, tt.bodyHasText) {
				t.Fatalf("mail = %q in %s\n%s", message.Subject, message.Data.Lang, message.Body)
			}
		})
	}
}

func TestValidateMailTranslations(t *testing.T) {
	for want, cfg := range map[string]SignupSettings{
		"translations.tr":  {Translations: map[string]SignupTranslation{"tr": {ResetBodyTemplate: "{{.Missing}}"}}},
		"invalid language": {Translations: map[string]SignupTranslation{"not a tag": {ResetSubject: "x"}}},
	} {
		if err := validateSignupTemplates(cfg); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want %s", err, want)
		}
	}

	if err := validateEmailTemplates(EmailSettings{Language: "ar"}); err == nil {
		t.Error("a default language without texts must be rejected")
	}
	if err := validateEmailTemplates(EmailSettings{Language: "tr"}); err != nil {
		t.Error(err)
	}
}

func TestExpiresText(t *testing.T) {
	for lifetime, want := range map[time.Duration]string{
		15 * time.Minute: "15 dakika",
		time.Hour:        "1 saat",
		90 * time.Minute: "1 saat 30 dakika",
		90 * time.Second: "1m30s",
	} {
		if got := expiresText(lifetime, "tr"); got != want {
			t.Errorf("%s = %q, want %q", lifetime, got, want)
		}
	}
}

func TestSendEmailEncodesBody(t *testing.T) {
	host, port, mails := startSMTP(t)
	cfg := EmailSettings{From: "a@example.com", SMTP: SMTPSettings{Host: host, Port: port}}

	subject, body := "E-postanızı doğrulayın", "Код: https://example.com/?code="+strings.Repeat("a", 1200)+"\n\n次のリンク"
	if err := sendEmail(cfg, "b@example.com", subject, body); err != nil {
		t.Fatal(err)
	}

	raw := <-mails
	for line := range strings.Lines(raw) {
		if len(line) > 998 {
			t.Fatalf("line of %d bytes", len(line))
		}
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return r > 127 }) {
		t.Fatal("mail is not ASCII")
	}

	message, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject")); got != subject {
		t.Errorf("subject = %q", got)
	}

	decoded, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(strings.ReplaceAll(string(decoded), "\r\n", "\n")); got != body {
		t.Errorf("body = %q", got)
	}
}

func serveSMTP(conn net.Conn, mails chan<- string) {
	defer conn.Close()

	text := textproto.NewConn(conn)
	_ = text.PrintfLine("220 test")

	for {
		line, err := text.ReadLine()
		if err != nil {
			return
		}

		switch line {
		case "DATA":
			_ = text.PrintfLine("354 go")
			raw, _ := io.ReadAll(text.DotReader())
			mails <- string(raw)
			_ = text.PrintfLine("250 ok")
		case "QUIT":
			_ = text.PrintfLine("221 bye")

			return
		default:
			_ = text.PrintfLine("250 ok")
		}
	}
}
