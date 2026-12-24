# Customize the Login Page

The page of the [`login`](/reference/server/http/middlewares/login) middleware can be changed at three levels. Start with the first one and go further only when it is not enough:

| Level | Use it for | You maintain |
| --- | --- | --- |
| [Configuration](#brand-the-page) | Logo, colors, layout, languages, links | A few lines of YAML |
| [CSS](#custom-css) | Details the configuration does not cover | A stylesheet |
| [Your own page](#your-own-page) | A completely different page | HTML and JavaScript |

Without any customization the page looks like this, only `info.title` is set:

![Default login page](/assets/login/default.png)

All pages on this document come from one runnable configuration, [`testdata/config/login_ui.yml`](https://github.com/rakunlabs/turna/blob/main/testdata/config/login_ui.yml). Run it in the repository and open `http://localhost:8082/`:

```sh
CONFIG_FILE=testdata/config/login_ui.yml go run cmd/turna/main.go
```

## Brand the page

Put your images in a folder and name them under `ui`:

```yaml
login:
  login:
    session_middleware: session
    path:
      base: /login/
    info:
      title: Acme Portal
    ui:
      assets_folder: ./login-assets
      logo: logo.svg
      logo_dark: logo-dark.svg
      favicon: favicon.svg
      subtitle: Sign in with your company account.
      colors:
        light:
          primary: "#0f766e"
        dark:
          primary: "#2dd4bf"
      links:
        - text: Privacy
          url: https://example.com/privacy
        - text: Help
          url: https://example.com/help
```

![Login page with logo, colors and links](/assets/login/brand.png)

The dark theme uses `logo_dark` and the `dark` colors:

![Branded login page in the dark theme](/assets/login/brand-dark.png)

- One `primary` color is enough. The hover shade, the button text and the link color are derived from it, so that text stays readable. Set them yourself to override.
- Everything in `assets_folder` is **public** at `{base}/auth/assets/`. Keep only files of the login page in it.
- Images can also be a URL: `logo: https://cdn.example.com/logo.svg`, a path such as `/static/logo.svg`, or a `data:` URL.
- Changes in the configuration apply when the middleware is loaded again; replaced files in `assets_folder` apply on the next page load.

## Split layout

`layout: split` puts the form next to a side panel that shows `background`. Without a `background` the panel uses the primary color. Screens narrower than 1024px show only the form.

```yaml
ui:
  assets_folder: ./login-assets
  logo: logo.svg
  layout: split
  background: background.svg
```

![Split layout with a background image](/assets/login/split.png)

In the default `center` layout `background` fills the whole page behind the card.

## Languages

These languages are built in:

| Tag | Language | Tag | Language |
| --- | --- | --- | --- |
| `en` | English | `pt-BR` | Portuguese (Brazil) |
| `de` | German | `tr` | Turkish |
| `es` | Spanish | `ru` | Russian |
| `fr` | French | `zh-CN` | Chinese (Simplified) |
| `it` | Italian | `zh-TW` | Chinese (Traditional) |
| `nl` | Dutch | `ja` | Japanese |
| `pl` | Polish | `ko` | Korean |

The page is in English until you choose something else. For one other language set `lang`:

```yaml
ui:
  lang: tr
```

![Login page in Turkish](/assets/login/turkish.png)

List several `languages` to let the page follow the visitor. A language menu then appears next to the theme button:

```yaml
ui:
  lang: en                       # when nothing matches the visitor
  languages: [en, tr, de, nl]    # or ["*"] for all
```

![Login page in Japanese with the language menu](/assets/login/japanese.png)

The first match wins:

1. `?lang=tr` in the URL of the login page, for an application that knows the language of its user
2. The language chosen in the menu before
3. `?ui_locales=` in the URL of the login page
4. The languages of the browser; `tr-TR` matches `tr`
5. `lang`, or the first of `languages` when `lang` is not set and `en` is not listed

Set `disable_language_switch: true` to hide the menu. The page then follows the URL and the browser only.

### Change texts or add a language

`translations` changes single texts of a language. The title and subtitle can also differ per language. A language that is not built in is added the same way; texts you leave out are shown in English.

```yaml
info:
  title: Acme Portal
ui:
  languages: [en, tr, sv]
  translations:
    tr:
      title: Acme Portalı
      subtitle: Şirket hesabınızla giriş yapın.
      texts:
        sign_in: Oturum aç
    sv:
      name: Svenska # shown in the menu
      texts:
        username: Användarnamn
        password: Lösenord
        sign_in: Logga in
```

With a single language, `ui.texts` is a shorter way to write the texts of `lang`. All keys are listed under [Text keys](#text-keys); a misspelled key is reported in the browser console.

### Emails

Verification and password reset emails of the [`auth`](/reference/server/http/middlewares/auth#mail-language) middleware follow the page: someone who signs up on the Turkish page gets a Turkish email, and the link in it opens the page in Turkish. The language is also saved to the new account and used for later emails.

A language you add with `translations` needs its email texts in the `auth` settings too, otherwise those emails are sent in the default language.

### What is not translated

- Rare server errors are shown as the server sends them, in English.
- Provider buttons show the `name` of the [`session`](/reference/server/http/middlewares/session) provider.

The built-in translations have not been reviewed by native speakers of every language. Corrections are welcome, the files are in [`_ui/src/locales`](https://github.com/rakunlabs/turna/tree/main/pkg/server/http/middleware/login/_ui/src/locales).

## Custom CSS

`css` is added after all other styles. For more than a few lines use `stylesheet` with a file of `assets_folder`.

```yaml
ui:
  theme: light
  disable_theme_switch: true
  radius: "0"
  colors:
    light:
      primary: "#e11d48"
  css: |
    .login-page { background: linear-gradient(160deg, #fde68a, #fb7185); }
    .login-card { border: 2px solid #111827; box-shadow: 8px 8px 0 #111827; background-image: none; }
    .login-title { text-transform: uppercase; letter-spacing: 0.05em; }
    .btn-provider[data-provider="GitHub"] { background: #111827; color: #fff; }
```

![Login page changed with CSS](/assets/login/css.png)

Use these selectors. Other classes belong to the build and can change in any release:

| Selector | Element |
| --- | --- |
| `.login-page` | Whole page. Also has `.login-split` in the split layout. |
| `.login-panel` | Side panel of the split layout. |
| `.login-card` | Card around the form. |
| `.login-logo` | Logo. Its height is `--logo-height`, default `2.5rem`. |
| `.login-title`, `.login-subtitle` | Heading and the text under it. |
| `.login-theme` | Theme button. |
| `.login-language` | Language menu. |
| `.login-links` | Links at the bottom. |
| `.field` | Text inputs. |
| `.btn`, `.btn-primary`, `.btn-secondary` | Buttons. |
| `.btn-passkey`, `.btn-provider` | Passkey and provider buttons; `data-provider` has the provider name. |
| `.link` | Text buttons such as "Forgot password?". |
| `html.dark` | Set on the page while the dark theme is active. |

## Your own page

With `external_folder: true` Turna keeps the login API and the next middleware serves the page. The [login SDK](/reference/server/http/middlewares/login#login-sdk) runs the flows, so the page only draws the form. The other `ui` fields have no effect here.

```yaml
server:
  http:
    middlewares:
      login:
        login:
          session_middleware: session
          path:
            base: /login/
          info:
            title: Welcome to Acme
          ui:
            external_folder: true
      login_page:
        folder:
          path: ./login-page
          prefix_path: /login/
          index: true
          spa: true
    routers:
      login:
        path: /login/*
        middlewares:
          - login
          - login_page
```

![A login page written from scratch](/assets/login/custom.png)

This is the whole script of the page above. It supports passwords with a second factor, passkeys and OAuth2 providers:

```html
<script type="module">
  import { createLogin, isWebAuthnSupported } from "./auth/sdk.js";

  const $ = (id) => document.getElementById(id);
  const form = $("form");
  const login = createLogin();
  const methods = await login.methods();
  const rememberMe = () => !methods.disable_remember_me && form.elements.remember.checked;

  const run = async (flow) => {
    $("error").textContent = "";
    try {
      await flow();
      login.finish();
    } catch (err) {
      if (err.mfaRequired) $("totp").hidden = false;
      $("error").textContent = err.message;
    }
  };

  $("title").textContent = methods.title;
  $("remember").hidden = !!methods.disable_remember_me;

  const password = methods.provider.password?.[0];
  form.hidden = !password;
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    run(() => login.password(password, {
      username: form.elements.username.value,
      password: form.elements.password.value,
      totp: form.elements.totp.value || undefined,
      rememberMe: rememberMe(),
    }));
  });

  const addButton = (text, flow) => {
    const button = document.createElement("button");
    button.textContent = text;
    button.addEventListener("click", () => run(flow));
    $("others").append(button);
  };

  if (isWebAuthnSupported()) {
    for (const link of methods.provider.passkey ?? []) {
      addButton("Use a passkey", () => login.passkey(link, { rememberMe: rememberMe() }));
    }
  }
  for (const link of methods.provider.code ?? []) {
    addButton(`Continue with ${link.name}`, () => login.code(link, { rememberMe: rememberMe() }));
  }
</script>
```

The markup is in [`testdata/login_ui/custom/index.html`](https://github.com/rakunlabs/turna/blob/main/testdata/login_ui/custom/index.html). Signup and password reset are not part of it, see the [SDK members](/reference/server/http/middlewares/login#login-sdk) for them.

## Reference

### `ui` fields

| Field | Default | Description |
| --- | --- | --- |
| `assets_folder` | | Local folder served publicly at `{base}/auth/assets/`. |
| `logo` | | Image above the title. |
| `logo_dark` | `logo` | Image for the dark theme. |
| `favicon` | built-in icon | Icon of the browser tab. |
| `background` | pattern | Image of the page, or of the panel in the split layout. |
| `layout` | `center` | `center` or `split`. |
| `theme` | `system` | First theme of a visitor: `system`, `light` or `dark`. |
| `disable_theme_switch` | `false` | Hide the theme button and always use `theme`. |
| `colors.light`, `colors.dark` | | Colors of each theme, see below. |
| `radius` | `0.5rem` | Corner radius as a CSS length. |
| `font_family` | system fonts | CSS font list. Load a web font with `@font-face` in `stylesheet`. |
| `subtitle` | | Text under the title of the sign-in form. |
| `lang` | `en` | Language of the page, or the fallback when `languages` is set. |
| `languages` | | Languages a visitor can use; `"*"` adds all. |
| `disable_language_switch` | `false` | Hide the language menu and ignore a language chosen in it before. |
| `translations` | | `name`, `title`, `subtitle` and `texts` by language tag. |
| `texts` | | Replaced texts of `lang` by key. |
| `links` | | List of `text` and `url` at the bottom of the card. |
| `stylesheet` | | CSS file loaded after the built-in styles. |
| `css` | | Inline CSS added after `stylesheet`. |
| `external_folder` | `false` | Serve the page from the next middleware. |

`logo`, `logo_dark`, `favicon`, `background` and `stylesheet` take a file name in `assets_folder`, a path starting with `/`, or a URL.

### Colors

Colors are written as `"#rgb"` or `"#rrggbb"`; keep the quotes, `#` starts a comment in YAML.

| Field | Used for |
| --- | --- |
| `primary` | Main button, focus ring. `dark` uses the one of `light` when it has none. |
| `primary_hover` | Main button under the pointer. Derived from `primary`. |
| `primary_text` | Text on the main button. Derived from `primary`. |
| `link` | Links. Derived from `primary`. |
| `background` | Page. |
| `surface` | Card and secondary buttons. |
| `field` | Inputs. |
| `hover` | Secondary buttons under the pointer. |
| `border` | Borders of inputs and buttons. |
| `divider` | Border of the card and separator lines. Same as `border` when only that is set. |
| `text`, `muted` | Main and secondary text. |

### Text keys

Keep the words in braces, they are filled in by the page.

| Key | Default |
| --- | --- |
| `username` | Username |
| `password` | Password |
| `show_password` | Show password |
| `authentication_code` | Authentication code |
| `authentication_code_hint` | Enter the code from your authenticator app, or a recovery code. |
| `remember_me` | Keep me signed in |
| `forgot_password` | Forgot password? |
| `sign_in` | Sign in |
| `signing_in` | Signing in… |
| `sign_in_with` | Sign in with |
| `or_continue_with` | Or continue with |
| `passkey` | Passkey |
| `provider_waiting` | Waiting for {provider}… |
| `provider_closed` | The {provider} window closed before sign-in finished. Try again to reopen it. |
| `new_here` | New here? |
| `create_account_link` | Create an account |
| `back_to_sign_in` | Back to sign in |
| `have_code` | I have a code |
| `optional` | (optional) |
| `name` | Name |
| `email` | Email |
| `password_hint` | At least {min} characters. |
| `signup_title` | Create an account |
| `signup_subtitle` | Sign up with your email address. |
| `signup_submit` | Create account |
| `signup_working` | Creating account… |
| `verify_title` | Verify your email |
| `verify_subtitle` | Enter the code from your verification email, or open the link it contains. |
| `verify_subtitle_sent` | We sent a code to {email}. Enter it below, or open the link in that email. |
| `verify_code` | Verification code |
| `verify_submit` | Verify email |
| `verify_working` | Verifying… |
| `reset_title` | Reset your password |
| `reset_subtitle` | Enter your account email and we'll send you a reset code. |
| `reset_submit` | Send reset code |
| `reset_working` | Sending… |
| `reset_confirm_title` | Choose a new password |
| `reset_confirm_subtitle` | Enter the code from your reset email and choose a new password. |
| `reset_confirm_subtitle_sent` | If {email} belongs to an account, a reset code is on its way. Enter it with your new password. |
| `reset_code` | Reset code |
| `new_password` | New password |
| `reset_confirm_submit` | Set new password |
| `reset_confirm_working` | Saving… |
| `enroll_title` | Make your next sign-in faster |
| `enroll_subtitle` | Create a passkey for this device and sign in next time with your fingerprint, face, or device PIN. |
| `enroll_device` | Device name |
| `enroll_device_placeholder` | Work laptop |
| `enroll_submit` | Create passkey |
| `enroll_working` | Waiting for this device… |
| `enroll_skip` | Not now |
| `enroll_note` | Your biometric data stays on this device. Only the public credential is stored. |
| `loading` | Loading sign-in options… |
| `load_error` | Sign-in options could not be loaded. Check your connection and try again. |
| `try_again` | Try again |
| `no_methods` | No sign-in methods are configured for this page. Contact your administrator. |
| `language` | Language |
| `theme_switch` | Theme: {theme}. Switch theme |
| `theme_light` | Light |
| `theme_dark` | Dark |
| `theme_system` | System |
| `error_invalid_credentials` | Invalid username or password |
| `error_invalid_totp` | The authentication code is invalid or was already used. |
| `error_code_expired` | The code is wrong or has expired. |
| `error_account_exists` | An account with this email already exists. |
| `error_network` | The server could not be reached. Check your connection and try again. |
| `error_passkey_cancelled` | Passkey was cancelled or timed out |
| `error_passkey_unsupported` | This browser cannot use this site's passkeys. Update the browser, or sign in another way. |
| `error_popup_blocked` | The sign-in window was blocked. Allow pop-ups and try again. |
| `notice_account_created` | Your account was created. You can sign in now. |
| `notice_email_verified` | Your email is verified. You can sign in now. |
| `notice_password_updated` | Your password was updated. You can sign in now. |
| `error_too_many_requests` | In English the message of the server, which has the waiting time. |
