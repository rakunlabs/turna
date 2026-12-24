<script lang="ts">
  import { onMount } from "svelte";

  import Instrument from "./ui/Instrument.svelte";
  import Section from "./ui/Section.svelte";
  import Seal from "./ui/Seal.svelte";
  import Entry from "./ui/Entry.svelte";
  import LanguagePicker from "./ui/LanguagePicker.svelte";
  import BreakSeal from "./ui/BreakSeal.svelte";
  import { isWebAuthnSupported, startRegistration } from "../lib/webauthn";
  import type { ServerCreationOptions } from "../lib/webauthn";
  import type { AnyRecord } from "../lib/api";
  import { fieldText, formatStamp } from "../lib/records";
  import { docket, session } from "../lib/state/session.svelte";
  import { around, duration, errorOf, i18n, localized, t, uiLanguages } from "../lib/state/i18n.svelte";
  import { issuedSecrets } from "../lib/state/issued-secrets.svelte";
  import { apiKeyRevisionHeaders } from "../lib/revisions";

  /**
   * The only page a person who is not an operator ever opens. It is written for
   * them: every control says what it does to their own sign-in, and the three
   * acts that cannot be taken back — dropping a passkey, dropping two-step
   * codes, replacing recovery codes — are sealed rather than confirmed.
   */

  type Me = {
    id: string;
    alias: string[];
    details: AnyRecord;
    roles: string[];
    permissions: string[];
    is_active: boolean;
    local: boolean;
    totp_enabled: boolean;
    passkey_count: number;
    password_min_length?: number;
  };

  type PasskeyMeta = { id: string; name: string; rp_id?: string; created_at: string; sign_count: number };

  let me = $state<Me | null>(null);
  let loadError = $state("");
  let passkeysError = $state("");
  let ownKeysError = $state("");
  const passwordMinLength = $derived(me?.password_min_length || 8);

  // roles / permissions lists: long grants collapse behind a count so the page
  // stays readable for an account that carries hundreds of permissions.
  const grantCap = 15;
  let showAllRoles = $state(false);
  let showAllPermissions = $state(false);
  const visibleRoles = $derived(
    showAllRoles ? (me?.roles ?? []) : (me?.roles ?? []).slice(0, grantCap),
  );
  const visiblePermissions = $derived(
    showAllPermissions ? (me?.permissions ?? []) : (me?.permissions ?? []).slice(0, grantCap),
  );

  // self access check
  let checkHost = $state("");
  let checkPath = $state("/");
  let checkMethod = $state("GET");
  let checkRunning = $state(false);
  let checkVerdict = $state<{
    allowed: boolean;
    host: string;
    path: string;
    method: string;
  } | null>(null);

  const verdictText = $derived(around(checkVerdict?.allowed ? "allowed_note" : "denied_note"));

  const checkMethodOptions = ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"];

  // password
  let currentPassword = $state("");
  let newPassword = $state("");
  let confirmPassword = $state("");

  // totp
  let totpCode = $state("");

  // passkeys
  let passkeys = $state<PasskeyMeta[]>([]);
  let passkeyLabel = $state("");
  let pendingPasskey = $state("");

  // personal access keys (only when the instance allows self-service issuing)
  type OwnKeyMeta = {
    id: string;
    name: string;
    description: string;
    disabled: boolean;
    revision?: number;
    expires_at?: string;
    created_at: string;
    last_used_at?: string;
  };

  let ownKeys = $state<OwnKeyMeta[]>([]);
  let ownKeyName = $state("");
  let ownKeyDescription = $state("");
  let ownKeyExpires = $state("720h");
  let pendingKeyRevoke = $state("");

  const ownKeyPresets = $derived([
    { label: duration(24, "hour"), value: "24h" },
    { label: duration(7, "day"), value: "168h" },
    { label: duration(30, "day"), value: "720h" },
    { label: duration(90, "day"), value: "2160h" },
    { label: t("key_no_expiry"), value: "" },
  ]);

  const patEnabled = $derived(session.capabilities?.api_key_self_service === true);

  const webauthnReady = isWebAuthnSupported();

  const profileName = $derived(fieldText(me?.details?.name));
  const profileEmail = $derived(fieldText(me?.details?.email));
  const aliases = $derived((me?.alias ?? []).filter(Boolean).join(", "));
  const passwordMismatch = $derived(confirmPassword.length > 0 && newPassword !== confirmPassword);
  const totpOn = $derived(me?.totp_enabled === true);

  async function copyText(value: string) {
    try {
      await navigator.clipboard.writeText(value);
      docket.commit(t("copied"));
    } catch {
      docket.reject(t("copy_refused"));
    }
  }

  async function loadMe() {
    loadError = "";
    try {
      const res = await session.request<Me>("me");
      me = res.payload;
    } catch (err) {
      // Keep what is already on screen (recovery codes shown once live under
      // it); only a first load with nothing to show falls back to the error.
      loadError = errorOf(err, "Cannot load account");
      if (me) docket.reject(loadError);
    }
  }

  async function saveLocale(locale: string) {
    const ok = await session.run(localized(async () => {
      await session.request("me/locale", { method: "POST", body: JSON.stringify({ locale }) });
    }));
    if (ok) {
      await i18n.use(locale);
      docket.commit(t("language_saved"));
    }
    await loadMe();
  }

  async function loadPasskeys() {
    try {
      const res = await session.request<PasskeyMeta[]>("passkey/credentials");
      passkeys = res.payload ?? [];
      passkeysError = "";
    } catch (err) {
      passkeysError = errorOf(err, "Passkeys could not be read");
    }
  }

  async function loadAll() {
    await loadMe();
    if (me) {
      await loadPasskeys();
      if (patEnabled) await loadOwnKeys();
    }
  }

  // ////////////////////////////////////////////////////////////////
  // personal access keys

  async function loadOwnKeys() {
    try {
      const res = await session.request<OwnKeyMeta[]>("api-keys");
      ownKeys = res.payload ?? [];
      ownKeysError = "";
    } catch (err) {
      ownKeysError = errorOf(err, "Access keys could not be read");
    }
  }

  async function createOwnKey() {
    if (session.busy || issuedSecrets.ownKey) return;
    const generation = issuedSecrets.generation;
    const ok = await session.run(localized(async () => {
      const res = await session.request<{ id: string; key: string; expires_at?: string }>(
        "api-keys",
        {
          method: "POST",
          body: JSON.stringify({
            name: ownKeyName.trim(),
            description: ownKeyDescription.trim(),
            expires_in: ownKeyExpires.trim(),
          }),
        },
      );

      if (generation !== issuedSecrets.generation) throw new Error("The account changed while the key was being issued");
      issuedSecrets.ownKey = res.payload.key;
      ownKeyName = "";
      ownKeyDescription = "";
      await loadOwnKeys();
    }), "Access key create failed");

    if (ok) {
      docket.commit(t("key_issued"));
    }
  }

  async function revokeOwnKey(id: string) {
    pendingKeyRevoke = "";

    const ok = await session.run(localized(async () => {
      const key = ownKeys.find((key) => key.id === id);
      await session.request(`api-keys/${encodeURIComponent(id)}`, { method: "DELETE", headers: apiKeyRevisionHeaders(key?.revision) });
      await loadOwnKeys();
    }), "Access key revoke failed");

    if (ok) {
      docket.commit(t("key_revoked"));
    }
  }

  function ownKeyLabel(key: OwnKeyMeta) {
    return key.name || key.id;
  }

  function ownKeyStanding(key: OwnKeyMeta): { label: string; state: "endorsed" | "broken" | "held" } {
    if (key.disabled) return { label: t("suspended"), state: "held" };
    if (key.expires_at && new Date(key.expires_at).getTime() < Date.now()) {
      return { label: t("expired"), state: "broken" };
    }

    return { label: t("active"), state: "endorsed" };
  }

  // ////////////////////////////////////////////////////////////////
  // password

  async function changePassword() {
    if (newPassword !== confirmPassword) {
      docket.reject(t("password_mismatch"));
      return;
    }

    const ok = await session.run(localized(async () => {
      await session.request("me/password", {
        method: "POST",
        body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
      });
    }), "Password update failed");

    if (!ok) return;

    currentPassword = "";
    newPassword = "";
    confirmPassword = "";
    docket.commit(t("password_changed"));
  }

  // ////////////////////////////////////////////////////////////////
  // totp

  async function totpRegister() {
    if (session.busy || issuedSecrets.totpSecret || issuedSecrets.recoveryCodes.length) return;
    const generation = issuedSecrets.generation;
    const ok = await session.run(localized(async () => {
      const res = await session.request<{ secret: string; url: string }>("totp/register", {
        method: "POST",
        body: "{}",
      });

      if (generation !== issuedSecrets.generation) throw new Error("The account changed during TOTP setup");
      issuedSecrets.totpSecret = res.payload.secret;
      issuedSecrets.totpURL = res.payload.url;
    }), "TOTP register failed");

    if (ok) docket.commit(t("totp_started"));
  }

  async function totpConfirm() {
    const generation = issuedSecrets.generation;
    const ok = await session.run(localized(async () => {
      const res = await session.request<{ recovery_codes?: string[] }>("totp/confirm", {
        method: "POST",
        body: JSON.stringify({ code: totpCode.trim() }),
      });

      if (generation !== issuedSecrets.generation) throw new Error("The account changed during TOTP confirmation");
      issuedSecrets.recoveryCodes = res.payload.recovery_codes ?? [];
      issuedSecrets.totpSecret = "";
      issuedSecrets.totpURL = "";
      totpCode = "";
      if (me) me.totp_enabled = true;
      await loadMe();
    }), "TOTP confirm failed");

    if (ok) docket.commit(t("totp_enabled"));
  }

  async function totpRecovery() {
    if (session.busy || issuedSecrets.recoveryCodes.length) return;
    const generation = issuedSecrets.generation;
    const ok = await session.run(localized(async () => {
      const res = await session.request<{ recovery_codes?: string[] }>("totp/recovery", {
        method: "POST",
        body: "{}",
      });

      if (generation !== issuedSecrets.generation) throw new Error("The account changed while recovery codes were being issued");
      issuedSecrets.recoveryCodes = res.payload.recovery_codes ?? [];
    }), "Recovery regenerate failed");

    if (ok) docket.commit(t("recovery_issued"));
  }

  async function totpDisable() {
    const ok = await session.run(localized(async () => {
      await session.request("totp", { method: "DELETE" });
      issuedSecrets.totpSecret = "";
      issuedSecrets.totpURL = "";
      issuedSecrets.recoveryCodes = [];
      if (me) me.totp_enabled = false;
      await loadMe();
    }), "TOTP disable failed");

    if (ok) docket.commit(t("totp_disabled"));
  }

  // ////////////////////////////////////////////////////////////////
  // passkeys

  async function passkeyRegister() {
    const ok = await session.run(localized(async () => {
      const begin = await session.request<{ session_id: string; options: ServerCreationOptions }>(
        "passkey/register",
        { method: "POST", body: "{}" },
      );

      const credential = await startRegistration(begin.payload.options);

      await session.request("passkey/register", {
        method: "POST",
        body: JSON.stringify({
          session_id: begin.payload.session_id,
          name: passkeyLabel.trim(),
          credential,
        }),
      });

      passkeyLabel = "";
      await Promise.all([loadPasskeys(), loadMe()]);
    }), "Passkey register failed");

    if (ok) docket.commit(t("passkey_registered"));
  }

  async function passkeyDelete(id: string) {
    pendingPasskey = "";

    const ok = await session.run(localized(async () => {
      await session.request(`passkey/credentials/${encodeURIComponent(id)}`, { method: "DELETE" });
      await Promise.all([loadPasskeys(), loadMe()]);
    }), "Passkey delete failed");

    if (ok) docket.commit(t("passkey_removed"));
  }

  function passkeyName(passkey: PasskeyMeta) {
    return passkey.name || passkey.id;
  }

  // ////////////////////////////////////////////////////////////////
  // self access check

  async function runSelfCheck() {
    checkRunning = true;
    docket.clearRejections();

    const terms = { host: checkHost.trim(), path: checkPath.trim(), method: checkMethod.trim() };

    try {
      const body = await session.raw<{ allowed: boolean }>("me/check", {
        method: "POST",
        body: JSON.stringify(terms),
      });

      checkVerdict = { allowed: Boolean(body.allowed), ...terms };
    } catch (err) {
      checkVerdict = null;
      docket.reject(errorOf(err, "Access check failed"));
    } finally {
      checkRunning = false;
    }
  }

  onMount(() => {
    void loadAll();
  });
</script>

{#snippet copyGlyph()}
  <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
    <rect x="5.6" y="5.6" width="8.6" height="8.6" stroke="currentColor" stroke-width="1.4" />
    <path
      d="M10.9 5.6V2.6a.8.8 0 0 0-.8-.8H2.6a.8.8 0 0 0-.8.8v7.5a.8.8 0 0 0 .8.8h3"
      stroke="currentColor"
      stroke-width="1.4"
      stroke-linecap="square"
    />
  </svg>
{/snippet}

<Instrument
  title={t("account_title")}
  note={t("account_note")}
>
  {#snippet custody()}
    {#if me}
      <span class="stamp">{t("signed_in_as")} <span class="serial stamp-raw">{me.id}</span></span>
      <Seal
        state={me.is_active ? "endorsed" : "broken"}
        label={me.is_active ? t("active") : t("suspended")}
      />
      <span class="stamp">{me.local ? t("local_account") : t("directory_account")}</span>
    {:else}
      <span class="stamp">{t("account_reading")}</span>
    {/if}
  {/snippet}

  {#if !me}
    <div class="border border-dashed border-rule px-6 py-14 text-center">
      <p class="text-[15px] font-semibold text-ink">
        {loadError ? t("account_unreadable") : t("account_reading")}
      </p>
      {#if loadError}
        <p class="mx-auto mt-2 max-w-[62ch] text-[13px] leading-[1.6] text-muted">{loadError}</p>
        <p class="mx-auto mt-3 max-w-[62ch] text-[13px] leading-[1.6] text-muted">
          {around("account_unreadable_note")[0]}<span class="serial">X-User</span>{around("account_unreadable_note")[1]}
        </p>
        <button type="button" class="act mt-6" disabled={session.busy} onclick={() => void loadAll()}>
          {t("try_again")}
        </button>
      {/if}
    </div>
  {:else}
    <Section title={t("who_title")} first>
      <dl class="divide-y divide-rule border-y border-rule">
        <div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[11rem_minmax(0,1fr)]">
          <dt class="stamp sm:pt-[3px]">{t("account_id")}</dt>
          <dd class="serial min-w-0 break-all text-[13px] text-ink">{me.id}</dd>
        </div>

        <div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[11rem_minmax(0,1fr)]">
          <dt class="stamp sm:pt-[3px]">{t("signin_names")}</dt>
          <dd class="serial min-w-0 break-all text-[13px] text-ink">{aliases || "—"}</dd>
        </div>

        {#if profileName}
          <div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[11rem_minmax(0,1fr)]">
            <dt class="stamp sm:pt-[3px]">{t("name")}</dt>
            <dd class="min-w-0 break-words text-[13px] text-ink">{profileName}</dd>
          </div>
        {/if}

        {#if profileEmail}
          <div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[11rem_minmax(0,1fr)]">
            <dt class="stamp sm:pt-[3px]">{t("email")}</dt>
            <dd class="min-w-0 break-all text-[13px] text-ink">{profileEmail}</dd>
          </div>
        {/if}

        <div class="grid gap-x-4 gap-y-0.5 py-2.5 sm:grid-cols-[11rem_minmax(0,1fr)]">
          <dt class="stamp sm:pt-[3px]">{t("lives_title")}</dt>
          <dd class="min-w-0 text-[13px] leading-[1.55] text-muted">
            {me.local
              ? t("lives_local")
              : t("lives_directory")}
          </dd>
        </div>
      </dl>

      <div class="mt-6 max-w-[24rem]">
        <LanguagePicker
          label={t("language")}
          languages={uiLanguages}
          native
          empty={t("language_empty")}
          hint={t("language_hint")}
          disabled={session.busy}
          bind:value={() => fieldText(me?.details?.locale), (v) => void saveLocale(v)}
        />
      </div>
    </Section>

    <Section
      title={t("access_title")}
      note={t("access_note")}
    >
      <div class="grid gap-x-10 gap-y-8 sm:grid-cols-2">
        <div class="min-w-0">
          <p class="stamp stamp-ink">{t("roles")} · {me.roles.length}</p>
          {#if me.roles.length === 0}
            <p class="mt-2 text-[13px] text-muted">{t("roles_none")}</p>
          {:else}
            <ul class="mt-2 divide-y divide-rule border-t border-rule">
              {#each visibleRoles as role, i (i)}
                <li class="serial break-all py-1.5 text-[12.5px] text-ink">{role}</li>
              {/each}
            </ul>
            {#if me.roles.length > grantCap}
              <button
                type="button"
                class="act act-quiet mt-2"
                aria-expanded={showAllRoles}
                onclick={() => (showAllRoles = !showAllRoles)}
              >
                {showAllRoles ? t("show_fewer") : t("show_all", { n: me.roles.length })}
              </button>
            {/if}
          {/if}
        </div>

        <div class="min-w-0">
          <p class="stamp stamp-ink">{t("permissions")} · {me.permissions.length}</p>
          {#if me.permissions.length === 0}
            <p class="mt-2 text-[13px] text-muted">{t("permissions_none")}</p>
          {:else}
            <ul class="mt-2 divide-y divide-rule border-t border-rule">
              {#each visiblePermissions as permission, i (i)}
                <li class="serial break-all py-1.5 text-[12.5px] text-ink">{permission}</li>
              {/each}
            </ul>
            {#if me.permissions.length > grantCap}
              <button
                type="button"
                class="act act-quiet mt-2"
                aria-expanded={showAllPermissions}
                onclick={() => (showAllPermissions = !showAllPermissions)}
              >
                {showAllPermissions ? t("show_fewer") : t("show_all", { n: me.permissions.length })}
              </button>
            {/if}
          {/if}
        </div>
      </div>
    </Section>

    <Section
      title={t("check_title")}
      note={t("check_note")}
    >
      <div class="grid gap-5 sm:grid-cols-3">
        <Entry
          label={t("host")}
          bind:value={checkHost}
          placeholder="api.example.com"
          mono
          hint={t("host_hint")}
        />

        <Entry
          label={t("path")}
          bind:value={checkPath}
          placeholder="/path/to/check"
          mono
          hint={t("path_hint")}
        />

        <div class="min-w-0">
          <label class="stamp block" for="self-check-method">{t("method")}</label>
          <input
            id="self-check-method"
            class="entry serial mt-1.5"
            list="self-check-methods"
            autocomplete="off"
            placeholder={t("method_placeholder")}
            bind:value={checkMethod}
          />
          <datalist id="self-check-methods">
            {#each checkMethodOptions as option (option)}
              <option value={option}></option>
            {/each}
          </datalist>
          <p class="mt-1.5 text-[12px] leading-[1.5] text-muted">
            {t("method_hint")}
          </p>
        </div>
      </div>

      <div class="mt-6 flex flex-wrap items-center gap-3">
        <button
          type="button"
          class="act act-primary"
          disabled={checkRunning || !checkPath.trim()}
          onclick={() => void runSelfCheck()}
        >
          {checkRunning ? t("checking") : t("check_run")}
        </button>

        {#if checkVerdict}
          <button
            type="button"
            class="act act-quiet"
            disabled={checkRunning}
            onclick={() => (checkVerdict = null)}
          >
            {t("check_clear")}
          </button>
        {/if}
      </div>

      <div role="status" aria-live="polite">
        {#if checkVerdict}
          <div class="mt-6 border border-rule bg-sheet px-5 py-5">
            <div class="flex items-center gap-3">
              <Seal
                state={checkVerdict.allowed ? "endorsed" : "broken"}
                label={checkVerdict.allowed ? t("allowed") : t("denied")}
              />
              <p class="text-[13.5px] leading-[1.6] text-ink">
                {verdictText[0]}<span class="serial break-all"
                  >{checkVerdict.method || "—"} {checkVerdict.host}{checkVerdict.path || "—"}</span
                >{verdictText[1]}
              </p>
            </div>
          </div>
        {/if}
      </div>
    </Section>

    {#if me.local}
      <Section
        title={t("password")}
        note={t("password_note")}
      >
        <div class="grid gap-5 sm:grid-cols-3">
          <Entry
            label={t("password_current")}
            type="password"
            autocomplete="current-password"
            bind:value={currentPassword}
          />
          <Entry
            label={t("password_new")}
            type="password"
            autocomplete="new-password"
            hint={t("password_min", { min: passwordMinLength })}
            invalid={newPassword.length > 0 && newPassword.length < passwordMinLength}
            bind:value={newPassword}
          />
          <Entry
            label={t("password_repeat")}
            type="password"
            autocomplete="new-password"
            hint={passwordMismatch ? t("password_mismatch") : ""}
            invalid={passwordMismatch}
            bind:value={confirmPassword}
          />
        </div>

        <div class="mt-6">
          <button
            type="button"
            class="act act-primary"
            disabled={session.busy ||
              !currentPassword ||
              newPassword.length < passwordMinLength ||
              newPassword !== confirmPassword}
            onclick={() => void changePassword()}
          >
            {session.busy ? t("password_changing") : t("password_change")}
          </button>
        </div>
      </Section>
    {/if}

    <Section
      title={t("totp_title")}
      note={t("totp_note")}
    >
      {#snippet aside()}
        <Seal state={totpOn ? "endorsed" : "void"} label={totpOn ? t("on") : t("off")} />
      {/snippet}

      {#if issuedSecrets.recoveryCodes.length > 0}
        <div class="guilloche stamp-in mb-8 border border-seal bg-sheet">
          <div class="hatch flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-seal/40 px-5 py-3">
            <span class="stamp text-seal">{t("shown_once")}</span>
            <span class="text-[13px] leading-[1.5] text-ink">
              {t("recovery_once")}
            </span>
          </div>

          <div class="px-5 py-6">
            <p class="max-w-[68ch] text-[13px] leading-[1.6] text-muted">
              {t("recovery_note")}
            </p>

            <ul class="mt-5 grid grid-cols-2 gap-x-6 gap-y-1 sm:grid-cols-3 lg:grid-cols-4">
              {#each issuedSecrets.recoveryCodes as code, i (i)}
                <li class="serial break-all border-b border-rule py-1.5 text-[13.5px] font-medium text-ink">
                  {code}
                </li>
              {/each}
            </ul>

            <div class="mt-6 flex flex-wrap gap-2">
              <button
                type="button"
                class="act act-primary"
                onclick={() => void copyText(issuedSecrets.recoveryCodes.join("\n"))}
              >
                {@render copyGlyph()}
                {t("copy")}
              </button>
              <button type="button" class="act" onclick={() => (issuedSecrets.recoveryCodes = [])}>
                {t("saved")}
              </button>
            </div>
          </div>
        </div>
      {/if}

      {#if issuedSecrets.totpSecret}
        <div class="border border-rule bg-sheet">
          <div class="border-b border-rule px-5 py-4">
            <p class="stamp stamp-ink">{t("totp_step1")}</p>
            <p class="mt-2 max-w-[68ch] text-[13px] leading-[1.6] text-muted">
              {t("totp_step1_note")}
            </p>

            <p class="serial mt-4 break-all text-[15px] font-semibold text-ink">{issuedSecrets.totpSecret}</p>
            <p class="serial mt-2 break-all text-[12px] leading-[1.55] text-muted">{issuedSecrets.totpURL}</p>

            <div class="mt-4 flex flex-wrap gap-2">
              <button type="button" class="act" onclick={() => void copyText(issuedSecrets.totpSecret)}>
                {@render copyGlyph()}
                {t("copy")}
              </button>
              <button type="button" class="act" onclick={() => void copyText(issuedSecrets.totpURL)}>
                {@render copyGlyph()}
                {t("totp_copy_link")}
              </button>
            </div>
          </div>

          <div class="px-5 py-4">
            <p class="stamp stamp-ink">{t("totp_step2")}</p>
            <div class="mt-3 flex flex-wrap items-end gap-4">
              <div class="w-40">
                <label class="stamp block" for="totp-confirm-code">{t("totp_code")}</label>
                <input
                  id="totp-confirm-code"
                  class="entry serial mt-1.5 text-[15px]"
                  placeholder="000000"
                  maxlength="6"
                  inputmode="numeric"
                  autocomplete="one-time-code"
                  bind:value={totpCode}
                />
              </div>
              <button
                type="button"
                class="act act-primary"
                disabled={session.busy || totpCode.trim().length !== 6}
                onclick={() => void totpConfirm()}
              >
                {session.busy ? t("checking") : t("totp_turn_on")}
              </button>
            </div>
            <p class="mt-3 max-w-[68ch] text-[12px] leading-[1.55] text-muted">
              {t("totp_step2_note")}
            </p>
          </div>
        </div>
      {:else if me.totp_enabled}
        <p class="max-w-[70ch] text-[13px] leading-[1.6] text-ink">
          {t("totp_on_note")}
        </p>

        <div class="mt-8 grid gap-8">
          <div>
            <p class="stamp stamp-ink">{t("recovery_replace")}</p>
            <p class="mt-2 max-w-[70ch] text-[13px] leading-[1.6] text-muted">
              {t("recovery_replace_note")}
            </p>
            <div class="mt-3">
              <BreakSeal
                consequence={t("recovery_consequence")}
                action={t("recovery_issue")}
                disabled={session.busy || issuedSecrets.recoveryCodes.length > 0}
                onconfirm={() => void totpRecovery()}
              />
            </div>
          </div>

          <div>
            <p class="stamp stamp-ink">{t("totp_turn_off")}</p>
            <p class="mt-2 max-w-[70ch] text-[13px] leading-[1.6] text-muted">
              {t("totp_turn_off_note")}
            </p>
            <div class="mt-3">
              <BreakSeal
                consequence={t("totp_off_consequence")}
                action={t("totp_turn_off")}
                disabled={session.busy}
                onconfirm={() => void totpDisable()}
              />
            </div>
          </div>
        </div>
      {:else}
        <p class="max-w-[70ch] text-[13px] leading-[1.6] text-ink">
          {t("totp_off_note")}
        </p>
        <div class="mt-5">
          <button
            type="button"
            class="act act-primary"
            disabled={session.busy}
            onclick={() => void totpRegister()}
          >
            {session.busy ? t("totp_preparing") : t("totp_setup")}
          </button>
        </div>
      {/if}
    </Section>

    <Section
      title={t("passkeys")}
      note={t("passkeys_note")}
    >
      {#snippet aside()}
        <span class="stamp">{t("passkeys_count", { n: passkeys.length })}</span>
      {/snippet}

      {#if passkeysError}
        <div class="border border-dashed border-seal/60 px-6 py-10 text-center" role="alert">
          <p class="text-[15px] font-semibold text-ink">{t("passkeys_unreadable")}</p>
          <p class="mx-auto mt-2 max-w-[58ch] text-[13px] leading-[1.6] text-muted">{passkeysError}</p>
          <button type="button" class="act mt-5" disabled={session.busy} onclick={() => void loadPasskeys()}>
          {t("try_again")}
          </button>
        </div>
      {:else if passkeys.length === 0}
        <div class="border border-dashed border-rule px-6 py-12 text-center">
          <p class="text-[15px] font-semibold text-ink">{t("passkeys_none")}</p>
          <p class="mx-auto mt-2 max-w-[58ch] text-[13px] leading-[1.6] text-muted">
            {t("passkeys_none_note")}
          </p>
        </div>
      {:else}
        <ul class="border-y border-rule">
          {#each passkeys as passkey (passkey.id)}
            <li class="border-b border-rule last:border-b-0">
              <div class="flex flex-wrap items-center gap-x-6 gap-y-2 py-3">
                <div class="min-w-0 flex-1 basis-64">
                  <p class="truncate text-[13.5px] font-medium text-ink">{passkeyName(passkey)}</p>
                  <p class="serial mt-0.5 truncate text-[12px] text-muted">
                    {passkey.rp_id || t("passkey_default_site")} · {t("passkey_date", { date: formatStamp(passkey.created_at) || "—" })}
                  </p>
                </div>

                <button
                  type="button"
                  class="act act-quiet shrink-0 text-seal hover:bg-seal/10 hover:text-seal"
                  aria-expanded={pendingPasskey === passkey.id}
                  onclick={() => (pendingPasskey = pendingPasskey === passkey.id ? "" : passkey.id)}
                >
                  {t("remove")}
                </button>
              </div>

              {#if pendingPasskey === passkey.id}
                <div class="pb-4">
                  <BreakSeal
                    consequence={t("passkey_consequence", { name: passkeyName(passkey) })}
                    action={t("passkey_remove")}
                    disabled={session.busy}
                    onconfirm={() => void passkeyDelete(passkey.id)}
                  />
                </div>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}

      {#if webauthnReady}
        <div class="mt-8 flex flex-wrap items-end gap-4">
          <div class="min-w-0 flex-1 basis-72">
            <label class="stamp block" for="passkey-label">{t("passkey_label")}</label>
            <input
              id="passkey-label"
              class="entry mt-1.5"
              placeholder={t("passkey_label_placeholder")}
              autocomplete="off"
              bind:value={passkeyLabel}
            />
            <p class="mt-1.5 text-[12px] leading-[1.5] text-muted">
              {t("passkey_label_hint")}
            </p>
          </div>

          <button
            type="button"
            class="act act-primary shrink-0"
            disabled={session.busy}
            onclick={() => void passkeyRegister()}
          >
            {session.busy ? t("passkey_waiting") : t("passkey_register")}
          </button>
        </div>
        <p class="mt-4 max-w-[70ch] text-[12.5px] leading-[1.55] text-muted">
          {t("passkey_privacy")}
        </p>
      {:else}
        <p class="mt-8 max-w-[70ch] text-[13px] leading-[1.6] text-muted">
          {t("passkey_unsupported")}
        </p>
      {/if}
    </Section>

    {#if patEnabled || issuedSecrets.ownKey}
      <Section
        title={t("keys")}
        note={t("keys_note")}
      >
        {#snippet aside()}
          <span class="stamp">{t("keys_count", { n: ownKeys.length })}</span>
        {/snippet}

        {#if issuedSecrets.ownKey}
          <div class="guilloche stamp-in mb-8 border border-seal bg-sheet">
            <div class="hatch flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-seal/40 px-5 py-3">
              <span class="stamp text-seal">{t("shown_once")}</span>
              <span class="text-[13px] leading-[1.5] text-ink">
                {t("key_once")}
              </span>
            </div>

            <div class="px-5 py-6">
              <p class="serial break-all text-[15px] font-semibold text-ink">{issuedSecrets.ownKey}</p>

              <div class="mt-5 flex flex-wrap gap-2">
                <button
                  type="button"
                  class="act act-primary"
                  onclick={() => void copyText(issuedSecrets.ownKey)}
                >
                  {@render copyGlyph()}
                  {t("copy")}
                </button>
                <button type="button" class="act" onclick={() => (issuedSecrets.ownKey = "")}>
                  {t("saved")}
                </button>
              </div>

              <p class="mt-4 max-w-[68ch] text-[12.5px] leading-[1.55] text-muted">
                {around("key_once_note")[0]}<span class="serial">X-API-Key</span>{around("key_once_note")[1]}
              </p>
            </div>
          </div>
        {/if}

        {#if ownKeysError}
          <div class="border border-dashed border-seal/60 px-6 py-10 text-center" role="alert">
            <p class="text-[15px] font-semibold text-ink">{t("keys_unreadable")}</p>
            <p class="mx-auto mt-2 max-w-[58ch] text-[13px] leading-[1.6] text-muted">{ownKeysError}</p>
            <button type="button" class="act mt-5" disabled={session.busy} onclick={() => void loadOwnKeys()}>
          {t("try_again")}
            </button>
          </div>
        {:else if ownKeys.length === 0}
          <div class="border border-dashed border-rule px-6 py-10 text-center">
            <p class="text-[15px] font-semibold text-ink">{t("keys_none")}</p>
            <p class="mx-auto mt-2 max-w-[58ch] text-[13px] leading-[1.6] text-muted">
              {t("keys_none_note")}
            </p>
          </div>
        {:else}
          <ul class="border-y border-rule">
            {#each ownKeys as key (key.id)}
              {@const standing = ownKeyStanding(key)}
              <li class="border-b border-rule last:border-b-0">
                <div class="flex flex-wrap items-center gap-x-6 gap-y-2 py-3">
                  <div class="min-w-0 flex-1 basis-64">
                    <p class="truncate text-[13.5px] font-medium text-ink">{ownKeyLabel(key)}</p>
                    {#if key.description}
                      <p class="mt-0.5 truncate text-[12px] text-muted">{key.description}</p>
                    {/if}
                    <p class="serial mt-0.5 truncate text-[12px] text-muted">
                      {t("key_issued_date", { date: formatStamp(key.created_at) || "—" })} ·
                      {key.expires_at ? t("key_expires_date", { date: formatStamp(key.expires_at) }) : t("key_expires_never")} ·
                      {key.last_used_at ? t("key_used_date", { date: formatStamp(key.last_used_at) }) : t("key_used_never")}
                    </p>
                  </div>

                  <Seal state={standing.state} label={standing.label} />

                  <button
                    type="button"
                    class="act act-quiet shrink-0 text-seal hover:bg-seal/10 hover:text-seal"
                    aria-expanded={pendingKeyRevoke === key.id}
                    onclick={() => (pendingKeyRevoke = pendingKeyRevoke === key.id ? "" : key.id)}
                  >
                    {t("revoke")}
                  </button>
                </div>

                {#if pendingKeyRevoke === key.id}
                  <div class="pb-4">
                    <BreakSeal
                      consequence={t("key_consequence", { name: ownKeyLabel(key) })}
                      action={t("key_revoke")}
                      disabled={session.busy}
                      onconfirm={() => void revokeOwnKey(key.id)}
                    />
                  </div>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}

        <div class="mt-8 flex flex-wrap items-end gap-4">
          <div class="min-w-0 flex-1 basis-64">
            <label class="stamp block" for="own-key-name">{t("key_label")}</label>
            <input
              id="own-key-name"
              class="entry mt-1.5"
              placeholder={t("key_label_placeholder")}
              autocomplete="off"
              bind:value={ownKeyName}
            />
            <p class="mt-1.5 text-[12px] leading-[1.5] text-muted">
              {t("key_label_hint")}
            </p>
          </div>

          <div class="min-w-0 flex-1 basis-64">
            <span class="stamp block">{t("key_email")}</span>
            <p class="serial mt-1.5 break-all text-[13px] text-ink">{profileEmail || t("key_email_none")}</p>
            <p class="mt-1.5 text-[12px] leading-[1.5] text-muted">
              {t("key_email_hint")}
            </p>
          </div>

          <div class="min-w-0 flex-1 basis-64">
            <label class="stamp block" for="own-key-description">{t("key_description")}</label>
            <input
              id="own-key-description"
              class="entry mt-1.5"
              placeholder={t("key_description_placeholder")}
              autocomplete="off"
              bind:value={ownKeyDescription}
            />
            <p class="mt-1.5 text-[12px] leading-[1.5] text-muted">
              {t("key_description_hint")}
            </p>
          </div>

          <div class="min-w-0 basis-48">
            <label class="stamp block" for="own-key-expires">{t("key_expires_in")}</label>
            <input
              id="own-key-expires"
              class="entry serial mt-1.5"
              placeholder="720h"
              autocomplete="off"
              bind:value={ownKeyExpires}
            />
          </div>

          <button
            type="button"
            class="act act-primary shrink-0"
            disabled={session.busy || Boolean(issuedSecrets.ownKey) || !patEnabled}
            onclick={() => void createOwnKey()}
          >
            {session.busy ? t("key_issuing") : t("key_issue")}
          </button>
        </div>

        <div class="mt-3 flex flex-wrap gap-2">
          {#each ownKeyPresets as preset (preset.value)}
            <button
              type="button"
              class="act {ownKeyExpires === preset.value ? 'act-primary' : ''}"
              aria-pressed={ownKeyExpires === preset.value}
              onclick={() => (ownKeyExpires = preset.value)}
            >
              {preset.label}
            </button>
          {/each}
        </div>
      </Section>
    {/if}
  {/if}
</Instrument>
