package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestMailLanguageIntegration follows the language from signup to the
// account and back into the password reset mail.
func TestMailLanguageIntegration(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DSN")
	if dsn == "" {
		t.Skip("AUTH_TEST_DSN is not set")
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	m := &Auth{PrefixPath: "/auth", Database: Database{DSN: dsn}, Encryption: Encryption{Key: "integration-test-key"}}
	middleware, err := m.Middleware(ctx, "auth-mails")
	if err != nil {
		t.Fatalf("middleware: %v", err)
	}

	server := httptest.NewServer(middleware(http.NotFoundHandler()))
	t.Cleanup(server.Close)

	const address = "it-mail-user@example.com"

	call := func(method, path, user, body string, out any) int {
		t.Helper()

		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if user != "" {
			req.Header.Set("X-User", user)
		}

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()

		if out != nil {
			if err := json.NewDecoder(res.Body).Decode(out); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
		}

		return res.StatusCode
	}

	host, port, mails := startSMTP(t)
	nextMail := func() (string, string) {
		t.Helper()

		select {
		case raw := <-mails:
			message, err := mail.ReadMessage(strings.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			subject, _ := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
			body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
			if err != nil {
				t.Fatal(err)
			}

			return subject, string(body)
		case <-time.After(10 * time.Second):
			t.Fatal("no mail arrived")

			return "", ""
		}
	}

	t.Cleanup(func() {
		for _, namespace := range []string{"email", "signup"} {
			call(http.MethodDelete, "/auth/v1/settings/"+namespace, "it-mail-admin", "", nil)
		}
		_, _ = m.store.DeleteOAuthClient(context.Background(), "it-mail-client")
	})

	for path, body := range map[string]string{
		"/auth/v1/settings/email":               fmt.Sprintf(`{"value":{"from":"a@example.com","smtp":{"host":%q,"port":%d}}}`, host, port),
		"/auth/v1/settings/signup":              `{"value":{"enabled":true,"password_reset":true}}`,
		"/auth/v1/oauth/clients/it-mail-client": `{"config":{"client_secret":"it-mail-secret","scope":["openid"]}}`,
	} {
		if code := call(http.MethodPut, path, "it-mail-admin", body, nil); code != http.StatusOK {
			t.Fatalf("put %s: %d", path, code)
		}
	}

	// client changes otherwise arrive with the debounced notification
	if err := m.cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}

	const client = `"client_id":"it-mail-client","client_secret":"it-mail-secret"`

	if code := call(http.MethodPost, "/auth/oauth2/signup", "", `{`+client+`,"email":"`+address+`","password":"it-mail-pass","lang":"tr-TR"}`, nil); code != http.StatusOK {
		t.Fatalf("signup: %d", code)
	}

	subject, body := nextMail()
	if subject != "E-postanızı doğrulayın" || !strings.Contains(body, "1 saat") {
		t.Fatalf("verify mail = %q\n%s", subject, body)
	}

	code := regexp.MustCompile(`[0-9a-f]{48}`).FindString(body)
	if status := call(http.MethodPost, "/auth/oauth2/signup/verify", "", `{"code":"`+code+`"}`, nil); status != http.StatusOK {
		t.Fatalf("verify: %d", status)
	}

	me := func() MeResponse {
		t.Helper()

		var out Response[MeResponse]
		if status := call(http.MethodGet, "/auth/v1/me", address, "", &out); status != http.StatusOK {
			t.Fatalf("me: %d", status)
		}

		return out.Payload
	}

	user := me()
	t.Cleanup(func() { call(http.MethodDelete, "/auth/v1/users/"+user.ID, "it-mail-admin", "", nil) })
	if user.Details["locale"] != "tr-TR" {
		t.Fatalf("locale = %v", user.Details["locale"])
	}

	reset := func(lang, want string) {
		t.Helper()

		if status := call(http.MethodPost, "/auth/oauth2/password-reset", "", `{`+client+`,"email":"`+address+`","lang":"`+lang+`"}`, nil); status != http.StatusOK {
			t.Fatalf("reset: %d", status)
		}
		if subject, _ := nextMail(); subject != want {
			t.Fatalf("reset mail = %q, want %q", subject, want)
		}
	}

	// the account wins over the request
	reset("de", "Parolanızı sıfırlayın")

	if status := call(http.MethodPost, "/auth/v1/me/locale", address, `{"locale":"not a tag"}`, nil); status != http.StatusBadRequest {
		t.Fatalf("invalid locale: %d", status)
	}
	if status := call(http.MethodPost, "/auth/v1/me/locale", address, `{"locale":"ja"}`, nil); status != http.StatusOK {
		t.Fatalf("set locale: %d", status)
	}
	reset("de", "パスワードの再設定")

	var caps Response[CapabilitiesResponse]
	if status := call(http.MethodGet, "/auth/v1/capabilities", address, "", &caps); status != http.StatusOK || caps.Payload.Locale != "ja" {
		t.Fatalf("capabilities locale = %q, status %d", caps.Payload.Locale, status)
	}

	if status := call(http.MethodPost, "/auth/v1/me/locale", address, `{"locale":""}`, nil); status != http.StatusOK {
		t.Fatalf("clear locale: %d", status)
	}
	if _, ok := me().Details["locale"]; ok {
		t.Fatal("locale was not removed")
	}
	reset("de", "Setzen Sie Ihr Passwort zurück")
	reset("", "Reset your password")
}

// startSMTP accepts mails and returns their raw content.
func startSMTP(t *testing.T) (string, int, <-chan string) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	mails := make(chan string, 8)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}

			go serveSMTP(conn, mails)
		}
	}()

	addr, _ := ln.Addr().(*net.TCPAddr)

	return addr.IP.String(), addr.Port, mails
}
