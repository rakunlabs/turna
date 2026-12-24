<script lang="ts">
  import { formToObject } from "./helper/form";
  import { onMount, tick } from "svelte";
  import {
    createLogin,
    LoginError,
    isWebAuthnSupported,
    flowFromURL,
    type LoginMethods,
    type LoginLink,
    type PasskeyEnrollmentStatus,
  } from "./sdk";
  import PasswordInput from "./components/PasswordInput.svelte";
  import RememberMe from "./components/RememberMe.svelte";
  import { language, languages, message, setLanguage, t, translation, ui } from "./helper/ui";
  import LanguageSelect from "./components/LanguageSelect.svelte";

  // The embedded UI is the reference consumer of the login SDK; external
  // login pages load the same module from `{base}/auth/sdk.js`.
  const loginClient = createLogin({
    base: import.meta.env.DEV ? "/login/" : new URL("./", window.location.href),
  });

  let error = "";
  let notice = "";
  let working = false;
  let pendingCode: number | null = null;
  let loaded = false;
  let loadFailed = false;
  let rememberMe = false;
  // set once the server asks for a second factor for the entered credentials
  let mfaRequired = false;

  // theme: user choice persisted in localStorage; "system" follows the OS.
  type Theme = "light" | "dark" | "system";
  const themeKey = "login-theme";
  // configured default and lock, set on <html> by the login middleware
  const { theme: defaultTheme, themeLock } = document.documentElement.dataset;
  const themeLocked = themeLock !== undefined;
  let theme: Theme = (defaultTheme as Theme) || "system";
  let themeLabel: Record<Theme, string>;
  $: themeLabel = {
    light: $t("theme_light"),
    dark: $t("theme_dark"),
    system: $t("theme_system"),
  };

  const applyTheme = (next: Theme) => {
    const dark =
      next === "dark" ||
      (next === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches);
    document.documentElement.classList.toggle("dark", dark);
  };

  const setTheme = (next: Theme) => {
    theme = next;
    try {
      localStorage.setItem(themeKey, next);
    } catch {
      // storage unavailable: theme lives for this page only
    }
    applyTheme(next);
  };

  const cycleTheme = () => {
    setTheme(theme === "system" ? "light" : theme === "light" ? "dark" : "system");
  };

  const initTheme = () => {
    try {
      const stored = themeLocked ? null : localStorage.getItem(themeKey);
      if (stored === "light" || stored === "dark" || stored === "system") {
        theme = stored;
      }
    } catch {
      // storage unavailable
    }
    applyTheme(theme);
    window
      .matchMedia("(prefers-color-scheme: dark)")
      .addEventListener("change", () => {
        if (theme === "system") applyTheme("system");
      });
  };

  type View = "signin" | "signup" | "verify" | "reset" | "reset-confirm" | "passkey-enrollment";
  let view: View = "signin";
  const split = ui.layout === "split";
  let username = "";
  let verifyCode = "";
  let resetCode = "";
  let passkeyLabel = "";
  // address the last signup/reset mail went to, echoed on the code screens
  let sentTo = "";
  let enrollmentStatus: PasskeyEnrollmentStatus | null = null;

  let authInfo: LoginMethods = {
    title: "Login",
    provider: {
      password: [],
      code: [],
    },
  };

  let providerSelected = "";

  $: passwordLink = authInfo.provider.password?.find((v) => v.name == providerSelected);
  $: canSignup = !!passwordLink?.signup_url;
  $: canReset = !!passwordLink?.password_reset_url;
  $: passwordMinLength = passwordLink?.password_min_length || 8;
  $: hasPassword = !!authInfo.provider.password?.length;
  $: passkeys = isWebAuthnSupported() ? authInfo.provider.passkey ?? [] : [];
  $: codes = authInfo.provider.code ?? [];
  $: hasAnyMethod = hasPassword || passkeys.length > 0 || codes.length > 0;
  $: showRememberMe = !authInfo.disable_remember_me && hasAnyMethod;

  // `?title=` wins over the configuration
  const titleParam = new URLSearchParams(window.location.search).get("title");
  $: title = titleParam || $translation.title || authInfo.title;
  $: if (loaded) document.title = title;

  $: heading = {
    signin: title,
    signup: $t("signup_title"),
    verify: $t("verify_title"),
    reset: $t("reset_title"),
    "reset-confirm": $t("reset_confirm_title"),
    "passkey-enrollment": $t("enroll_title"),
  }[view];

  $: subtitle = {
    signin: $translation.subtitle || ui.subtitle || "",
    signup: $t("signup_subtitle"),
    verify: sentTo ? $t("verify_subtitle_sent", { email: sentTo }) : $t("verify_subtitle"),
    reset: $t("reset_subtitle"),
    "reset-confirm": sentTo
      ? $t("reset_confirm_subtitle_sent", { email: sentTo })
      : $t("reset_confirm_subtitle"),
    "passkey-enrollment": $t("enroll_subtitle"),
  }[view];

  // The SDK normalizes backend {message, error} envelopes, embedded OAuth2
  // error bodies and credential mismatches into LoginError.
  const errorMessage = (reason: unknown) => {
    if (!(reason instanceof LoginError)) return String(reason);

    return reason.code ? message(`error_${reason.code}`, reason.message) : reason.message;
  };

  // Moves focus to the first field of each view so keyboard users and
  // screen readers land on the new step.
  const focusOnMount = (node: HTMLElement) => {
    tick().then(() => node.focus());
  };

  const changeLanguage = async (code: string) => {
    await setLanguage(code);
    // written in the previous language
    error = "";
    notice = "";
  };

  const switchView = (next: View) => {
    view = next;
    mfaRequired = false;
    error = "";
    notice = "";
  };

  const finishLogin = async () => {
    try {
      const status = await loginClient.passkeyEnrollmentStatus();
      if (status.prompt) {
        enrollmentStatus = status;
        switchView("passkey-enrollment");
        return;
      }
    } catch (reason: unknown) {
      // Enrollment is optional; a policy check must never block a valid login.
      console.error(errorMessage(reason));
    }

    loginClient.finish();
  };

  const enrollPasskey = async () => {
    if (working) return;

    working = true;
    error = "";
    try {
      await loginClient.enrollPasskey({ name: passkeyLabel });
      loginClient.finish();
    } catch (reason: unknown) {
      error = errorMessage(reason);
    } finally {
      working = false;
    }
  };

  const skipPasskeyEnrollment = () => {
    if (enrollmentStatus) loginClient.snoozePasskeyEnrollment(enrollmentStatus);
    loginClient.finish();
  };

  const signup = async (
    e: SubmitEvent & { currentTarget: EventTarget & HTMLFormElement },
  ) => {
    e.preventDefault();
    if (working || !passwordLink?.signup_url) {
      return;
    }

    working = true;
    error = "";
    const data = formToObject(e.currentTarget);
    try {
      const result = await loginClient.signup(passwordLink, {
        name: data.name,
        email: data.email,
        password: data.password,
        lang: $language,
      });

      if (result.verificationRequired) {
        sentTo = data.email;
        switchView("verify");
      } else {
        switchView("signin");
        notice = message("notice_account_created", result.message);
      }
    } catch (reason: unknown) {
      error = errorMessage(reason);
    } finally {
      working = false;
    }
  };

  const signupVerify = async (
    e: SubmitEvent & { currentTarget: EventTarget & HTMLFormElement },
  ) => {
    e.preventDefault();
    if (working || !passwordLink?.signup_verify_url) {
      return;
    }

    working = true;
    error = "";
    const data = formToObject(e.currentTarget);
    try {
      const result = await loginClient.signupVerify(passwordLink, data.code.trim());
      switchView("signin");
      notice = message("notice_email_verified", result);
    } catch (reason: unknown) {
      error = errorMessage(reason);
    } finally {
      working = false;
    }
  };

  const resetRequest = async (
    e: SubmitEvent & { currentTarget: EventTarget & HTMLFormElement },
  ) => {
    e.preventDefault();
    if (working || !passwordLink?.password_reset_url) {
      return;
    }

    working = true;
    error = "";
    const data = formToObject(e.currentTarget);
    try {
      await loginClient.resetRequest(passwordLink, { email: data.email, lang: $language });
      sentTo = data.email;
      switchView("reset-confirm");
    } catch (reason: unknown) {
      error = errorMessage(reason);
    } finally {
      working = false;
    }
  };

  const resetConfirm = async (
    e: SubmitEvent & { currentTarget: EventTarget & HTMLFormElement },
  ) => {
    e.preventDefault();
    if (working || !passwordLink?.password_reset_confirm_url) {
      return;
    }

    working = true;
    error = "";
    const data = formToObject(e.currentTarget);
    try {
      const result = await loginClient.resetConfirm(passwordLink, data.code.trim(), data.password);
      switchView("signin");
      notice = message("notice_password_updated", result);
    } catch (reason: unknown) {
      error = errorMessage(reason);
    } finally {
      working = false;
    }
  };

  const signin = async (
    e: SubmitEvent & { currentTarget: EventTarget & HTMLFormElement },
  ) => {
    e.preventDefault();
    // prevent multiple click
    if (working) {
      return;
    }

    working = true;
    error = "";
    notice = "";
    const data = formToObject(e.currentTarget);
    try {
      if (!passwordLink) {
        throw new LoginError("Provider not found");
      }

      await loginClient.password(passwordLink, {
        username: data.username,
        password: data.password,
        totp: data.totp?.trim(),
        rememberMe,
        extra: data,
      });

      await finishLogin();

      return;
    } catch (reason: unknown) {
      if (reason instanceof LoginError && reason.mfaRequired && !mfaRequired) {
        mfaRequired = true;
      } else {
        error = errorMessage(reason);
      }
    } finally {
      working = false;
    }
  };

  const passkeySignin = async (link: LoginLink) => {
    if (working) {
      return;
    }

    working = true;
    error = "";
    notice = "";
    try {
      // username scopes credentials when filled; empty uses discoverable flow
      await loginClient.passkey(link, {
        username: username.trim() || undefined,
        rememberMe,
      });

      await finishLogin();

      return;
    } catch (reason: unknown) {
      error = errorMessage(reason);
    } finally {
      working = false;
    }
  };

  const info = async () => {
    loadFailed = false;
    try {
      const methods = await loginClient.methods();
      if (methods.provider.password?.length) {
        providerSelected = methods.provider.password[0].name;
      }

      authInfo = methods;
    } catch (reason: unknown) {
      console.error(errorMessage(reason));
      loadFailed = true;
    }
  };

  const retryInfo = async () => {
    loaded = false;
    await info();
    loaded = true;
  };

  const codeSignin = (link: LoginLink, index: number) => {
    if (pendingCode === index) return;

    error = "";
    notice = "";
    pendingCode = index;
    loginClient
      .code(link, {
        rememberMe,
        onPopupClosed: () => {
          if (pendingCode === index) pendingCode = null;
          error = $t("provider_closed", { provider: link.name });
        },
      })
      .then(() => finishLogin())
      .catch((reason: unknown) => {
        error = errorMessage(reason);
      })
      .finally(() => {
        if (pendingCode === index) pendingCode = null;
      });
  };

  onMount(async () => {
    initTheme();
    await info();

    if (!!authInfo.error) {
      error = authInfo.error;
    }

    // magic links from signup/reset mails come back with flow + code
    const flowState = flowFromURL();
    if (flowState?.flow === "verify") {
      view = "verify";
      verifyCode = flowState.code;
    } else if (flowState?.flow === "reset") {
      view = "reset-confirm";
      resetCode = flowState.code;
    }

    loaded = true;
  });
</script>

<div
  class={split
    ? "login-page login-split relative flex min-h-screen w-full bg-surface"
    : "login-page relative flex min-h-screen w-full flex-col items-center bg-canvas sm:pt-16"}
>
  {#if split}
    <div class="login-panel hidden flex-1 bg-brand lg:block" aria-hidden="true"></div>
  {/if}
  <main
    class={split
      ? "mx-auto flex w-full flex-col justify-center sm:max-w-[26rem] sm:p-5 lg:mx-0 lg:max-w-[30rem] lg:px-14"
      : "mx-auto w-full sm:max-w-[23rem] sm:p-5 sm:pt-0"}
  >
    <div
      class={split
        ? "login-card relative bg-surface px-5 py-5 text-ink"
        : "login-card relative border-y border-divider bg-surface px-5 py-5 text-ink shadow-[0_1px_2px_rgb(0_0_0/0.04),0_8px_24px_-12px_rgb(0_0_0/0.12)] sm:rounded-lg sm:border sm:px-6 sm:py-6"}
    >
      {#if languages.length > 1 && !ui.language_lock}
        <LanguageSelect
          {languages}
          value={$language}
          label={$t("language")}
          className={themeLocked ? "right-3 sm:right-4" : "right-11 sm:right-12"}
          onChange={changeLanguage}
        />
      {/if}
      {#if !themeLocked}
        <button
          type="button"
          on:click={cycleTheme}
          aria-label={$t("theme_switch", { theme: themeLabel[theme] })}
          title={themeLabel[theme]}
          class="login-theme absolute right-3 top-4 flex h-8 w-8 sm:right-4 sm:top-5 items-center justify-center rounded-md text-muted transition hover:bg-hover hover:text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-brand/40"
        >
          <!-- lucide sun / moon / monitor -->
          <svg
            width="16"
            height="16"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            {#if theme === "light"}
              <circle cx="12" cy="12" r="4"></circle>
              <path d="M12 2v2"></path>
              <path d="M12 20v2"></path>
              <path d="m4.93 4.93 1.41 1.41"></path>
              <path d="m17.66 17.66 1.41 1.41"></path>
              <path d="M2 12h2"></path>
              <path d="M20 12h2"></path>
              <path d="m6.34 17.66-1.41 1.41"></path>
              <path d="m19.07 4.93-1.41 1.41"></path>
            {:else if theme === "dark"}
              <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z"></path>
            {:else}
              <rect width="20" height="14" x="2" y="3" rx="2"></rect>
              <line x1="8" x2="16" y1="21" y2="21"></line>
              <line x1="12" x2="12" y1="17" y2="21"></line>
            {/if}
          </svg>
        </button>
      {/if}

      {#if ui.logo}
        <img src={ui.logo} alt="" class={`login-logo ${ui.logo_dark ? "dark:hidden" : ""}`} />
      {/if}
      {#if ui.logo_dark}
        <img src={ui.logo_dark} alt="" class="login-logo hidden dark:block" />
      {/if}

      {#if view === "passkey-enrollment"}
        <div class="mb-5 flex h-12 w-12 items-center justify-center rounded-full bg-brand/10 text-brand">
          <svg
            width="25"
            height="25"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path d="M12 10a2 2 0 0 0-2 2c0 1.02-.1 2.51-.26 4"></path>
            <path d="M14 13.12c0 2.38 0 6.38-1 8.88"></path>
            <path d="M17.29 21.02c.12-.6.43-2.3.5-3.02"></path>
            <path d="M2 12a10 10 0 0 1 18-6"></path>
            <path d="M2 16h.01"></path>
            <path d="M21.8 16c.2-2 .131-5.354 0-6"></path>
            <path d="M5 19.5C5.5 18 6 15 6 12a6 6 0 0 1 .34-2"></path>
            <path d="M8.65 22c.21-.66.45-1.32.57-2"></path>
            <path d="M9 6.8a6 6 0 0 1 9 5.2v2"></path>
          </svg>
        </div>
      {/if}

      <h1 class="login-title pr-[4.5rem] text-xl font-semibold tracking-tight [line-height:1.2] [text-wrap:balance]">
        <span class={loaded ? "" : "invisible"}>{heading}</span>
      </h1>
      {#if subtitle}
        <p class="login-subtitle mt-1 text-sm leading-6 text-muted [overflow-wrap:anywhere]">{subtitle}</p>
      {/if}

      <div class="mt-5">
        {#if notice != ""}
          <div
            role="status"
            class="mb-5 flex gap-2.5 rounded-md border border-success-line bg-success-bg px-3 py-2.5 text-sm text-success"
          >
            <svg class="mt-0.5 shrink-0" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
              <circle cx="12" cy="12" r="10"></circle>
              <path d="m9 12 2 2 4-4"></path>
            </svg>
            <span class="min-w-0 [overflow-wrap:anywhere]">{notice}</span>
          </div>
        {/if}
        <div aria-live="assertive" aria-atomic="true">
          {#if error != ""}
            <div
              class="mb-5 flex gap-2.5 rounded-md border border-danger-line bg-danger-bg px-3 py-2.5 text-sm text-danger"
            >
              <svg class="mt-0.5 shrink-0" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <circle cx="12" cy="12" r="10"></circle>
                <line x1="12" x2="12" y1="8" y2="12"></line>
                <line x1="12" x2="12.01" y1="16" y2="16"></line>
              </svg>
              <span class="min-w-0 [overflow-wrap:anywhere]">{error}</span>
            </div>
          {/if}
        </div>

        {#if !loaded}
          <p role="status" class="py-6 text-center text-sm text-muted">{$t("loading")}</p>
        {:else if loadFailed && view === "signin"}
          <div role="alert" class="space-y-3">
            <p class="text-sm leading-6 text-muted">{$t("load_error")}</p>
            <button type="button" class="btn btn-secondary" on:click={retryInfo}>{$t("try_again")}</button>
          </div>
        {:else if view === "signin" && !hasAnyMethod}
          <p class="text-sm leading-6 text-muted">
            {$t("no_methods")}
          </p>
        {:else if view === "signin"}
          {#if hasPassword}
            <form on:submit|preventDefault|stopPropagation={signin} class="space-y-3">
              {#if (authInfo.provider.password?.length ?? 0) > 1}
                <div>
                  <label class="block text-sm font-medium" for="provider">{$t("sign_in_with")}</label>
                  <select id="provider" bind:value={providerSelected} on:change={() => (mfaRequired = false)} class="field">
                    {#each authInfo.provider.password ?? [] as provider}
                      <option value={provider.name}>{provider.name}</option>
                    {/each}
                  </select>
                </div>
              {/if}
              <div>
                <label class="block text-sm font-medium" for="username">{$t("username")}</label>
                <input
                  id="username"
                  type="text"
                  name="username"
                  required
                  bind:value={username}
                  on:input={() => (mfaRequired = false)}
                  autocomplete="username"
                  autocapitalize="none"
                  spellcheck="false"
                  class="field"
                  use:focusOnMount
                />
              </div>
              <div>
                <div class="flex items-baseline justify-between gap-3">
                  <label class="block text-sm font-medium" for="password">{$t("password")}</label>
                  {#if canReset}
                    <button type="button" class="link" on:click={() => switchView("reset")}>
                      {$t("forgot_password")}
                    </button>
                  {/if}
                </div>
                <PasswordInput id="password" name="password" autocomplete="current-password" required />
              </div>
              {#if mfaRequired}
                <div>
                  <label class="block text-sm font-medium" for="totp">{$t("authentication_code")}</label>
                  <input
                    id="totp"
                    type="text"
                    name="totp"
                    required
                    autocomplete="one-time-code"
                    autocapitalize="none"
                    spellcheck="false"
                    aria-describedby="totp-hint"
                    class="field font-mono tracking-wide"
                    use:focusOnMount
                  />
                  <p id="totp-hint" class="mt-1.5 text-xs text-muted">
                    {$t("authentication_code_hint")}
                  </p>
                </div>
              {/if}
              {#if showRememberMe}
                <RememberMe bind:checked={rememberMe} />
              {/if}
              <button type="submit" class="btn btn-primary !mt-5" disabled={working}>
                {working ? $t("signing_in") : $t("sign_in")}
              </button>
            </form>
          {:else if showRememberMe}
            <RememberMe bind:checked={rememberMe} />
          {/if}

          {#if passkeys.length || codes.length}
            {#if hasPassword}
              <div class="my-5 flex items-center gap-3 text-xs text-muted" role="separator">
                <span class="h-px flex-1 bg-divider"></span>
                {$t("or_continue_with")}
                <span class="h-px flex-1 bg-divider"></span>
              </div>
            {:else}
              <div class="mt-5"></div>
            {/if}
            <div class="space-y-2">
              {#each passkeys as provider}
                <button
                  type="button"
                  title={provider.url}
                  on:click={() => passkeySignin(provider)}
                  disabled={working}
                  data-provider={provider.name}
                  class="btn btn-secondary btn-passkey"
                >
                  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                    <path d="M2 18v3c0 .6.4 1 1 1h4v-3h3v-3h2l1.4-1.4a6.5 6.5 0 1 0-4-4Z"></path>
                    <circle cx="16.5" cy="7.5" r=".5"></circle>
                  </svg>
                  {$t("passkey")}{passkeys.length > 1 ? ` (${provider.name})` : ""}
                </button>
              {/each}
              {#each codes as provider, index}
                <button
                  type="button"
                  title={provider.url}
                  on:click={() => codeSignin(provider, index)}
                  disabled={working || pendingCode === index}
                  aria-busy={pendingCode === index}
                  data-provider={provider.name}
                  class="btn btn-secondary btn-provider"
                >
                  {#if pendingCode === index}
                    <span class="min-w-0 truncate">{$t("provider_waiting", { provider: provider.name })}</span>
                  {:else}
                    <!-- lang: Turkish casing would turn "internal" into "İnternal" -->
                    <span class="min-w-0 truncate capitalize" lang="en">{provider.name}</span>
                  {/if}
                </button>
              {/each}
            </div>
          {/if}

          {#if canSignup}
            <p class="mt-5 text-center text-sm text-muted">
              {$t("new_here")}
              <button type="button" class="link" on:click={() => switchView("signup")}>{$t("create_account_link")}</button>
            </p>
          {/if}
        {:else if view === "signup"}
          <form on:submit|preventDefault|stopPropagation={signup} class="space-y-3">
            <div>
              <label class="block text-sm font-medium" for="signup-name">
                {$t("name")} <span class="font-normal text-muted">{$t("optional")}</span>
              </label>
              <input id="signup-name" type="text" name="name" autocomplete="name" class="field" use:focusOnMount />
            </div>
            <div>
              <label class="block text-sm font-medium" for="signup-email">{$t("email")}</label>
              <input id="signup-email" type="email" name="email" required autocomplete="email" class="field" />
            </div>
            <div>
              <label class="block text-sm font-medium" for="signup-password">{$t("password")}</label>
              <PasswordInput
                id="signup-password"
                name="password"
                minlength={passwordMinLength}
                required
                autocomplete="new-password"
                describedby="signup-password-hint"
              />
              <p id="signup-password-hint" class="mt-1.5 text-xs text-muted">
                {$t("password_hint", { min: passwordMinLength })}
              </p>
            </div>
            <button type="submit" class="btn btn-primary !mt-5" disabled={working}>
              {working ? $t("signup_working") : $t("signup_submit")}
            </button>
          </form>
          <div class="mt-5 flex justify-between gap-4">
            <button type="button" class="link" on:click={() => switchView("signin")}>{$t("back_to_sign_in")}</button>
            <button type="button" class="link" on:click={() => switchView("verify")}>{$t("have_code")}</button>
          </div>
        {:else if view === "verify"}
          <form on:submit|preventDefault|stopPropagation={signupVerify} class="space-y-3">
            <div>
              <label class="block text-sm font-medium" for="verify-code">{$t("verify_code")}</label>
              <input
                id="verify-code"
                type="text"
                name="code"
                required
                bind:value={verifyCode}
                autocomplete="one-time-code"
                autocapitalize="none"
                spellcheck="false"
                class="field font-mono tracking-wide"
                use:focusOnMount
              />
            </div>
            <button type="submit" class="btn btn-primary !mt-5" disabled={working}>
              {working ? $t("verify_working") : $t("verify_submit")}
            </button>
          </form>
          <div class="mt-5">
            <button type="button" class="link" on:click={() => switchView("signin")}>{$t("back_to_sign_in")}</button>
          </div>
        {:else if view === "reset"}
          <form on:submit|preventDefault|stopPropagation={resetRequest} class="space-y-3">
            <div>
              <label class="block text-sm font-medium" for="reset-email">{$t("email")}</label>
              <input id="reset-email" type="email" name="email" required autocomplete="email" class="field" use:focusOnMount />
            </div>
            <button type="submit" class="btn btn-primary !mt-5" disabled={working}>
              {working ? $t("reset_working") : $t("reset_submit")}
            </button>
          </form>
          <div class="mt-5 flex justify-between gap-4">
            <button type="button" class="link" on:click={() => switchView("signin")}>{$t("back_to_sign_in")}</button>
            <button type="button" class="link" on:click={() => switchView("reset-confirm")}>{$t("have_code")}</button>
          </div>
        {:else if view === "reset-confirm"}
          <form on:submit|preventDefault|stopPropagation={resetConfirm} class="space-y-3">
            <div>
              <label class="block text-sm font-medium" for="reset-code">{$t("reset_code")}</label>
              <input
                id="reset-code"
                type="text"
                name="code"
                required
                bind:value={resetCode}
                autocomplete="one-time-code"
                autocapitalize="none"
                spellcheck="false"
                class="field font-mono tracking-wide"
                use:focusOnMount
              />
            </div>
            <div>
              <label class="block text-sm font-medium" for="reset-password">{$t("new_password")}</label>
              <PasswordInput
                id="reset-password"
                name="password"
                minlength={passwordMinLength}
                required
                autocomplete="new-password"
                describedby="reset-password-hint"
              />
              <p id="reset-password-hint" class="mt-1.5 text-xs text-muted">
                {$t("password_hint", { min: passwordMinLength })}
              </p>
            </div>
            <button type="submit" class="btn btn-primary !mt-5" disabled={working}>
              {working ? $t("reset_confirm_working") : $t("reset_confirm_submit")}
            </button>
          </form>
          <div class="mt-5">
            <button type="button" class="link" on:click={() => switchView("signin")}>{$t("back_to_sign_in")}</button>
          </div>
        {:else if view === "passkey-enrollment"}
          <div>
            <label class="block text-sm font-medium" for="passkey-label">
              {$t("enroll_device")} <span class="font-normal text-muted">{$t("optional")}</span>
            </label>
            <input
              id="passkey-label"
              type="text"
              bind:value={passkeyLabel}
              autocomplete="off"
              placeholder={$t("enroll_device_placeholder")}
              class="field"
            />
          </div>

          <div class="mt-6 space-y-3">
            <button type="button" class="btn btn-primary" disabled={working} on:click={enrollPasskey} use:focusOnMount>
              {working ? $t("enroll_working") : $t("enroll_submit")}
            </button>
            <button type="button" class="btn btn-secondary" disabled={working} on:click={skipPasskeyEnrollment}>
              {$t("enroll_skip")}
            </button>
          </div>
          <p class="mt-4 text-xs leading-5 text-muted">
            {$t("enroll_note")}
          </p>
        {/if}
      </div>

      {#if ui.links?.length}
        <nav class="login-links mt-6 flex flex-wrap justify-center gap-x-4 gap-y-1 border-t border-divider pt-4 text-xs text-muted">
          {#each ui.links as link}
            <a href={link.url} class="rounded-sm underline-offset-4 hover:text-ink hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-brand/40">{link.text}</a>
          {/each}
        </nav>
      {/if}
    </div>
  </main>
</div>
