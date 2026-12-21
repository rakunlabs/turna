<script lang="ts">
  import { onDestroy } from "svelte";
  import { revisionHeaders } from "../../lib/revisions";
  import { editor } from "../../lib/state/editor.svelte";
  import { session, statusOf } from "../../lib/state/session.svelte";

  const draft = $derived(editor.getString("client_secret"));
  const stored = $derived(Boolean(editor.loadedID) && editor.id.trim() === editor.loadedID && editor.getBool("client_secret_set") && editor.record().client_secret !== null);
  const restricted = $derived(session.capabilities?.anonymous_admin || session.capabilities?.bootstrap_admin);
  // Never write a revealed value to the draft, raw JSON or dirty-state baseline.
  let revealed = $state("");
  let visible = $state(false);
  let pending = $state<AbortController | null>(null);
  let error = $state("");
  let timer: ReturnType<typeof setTimeout>;

  function hide() {
    clearTimeout(timer);
    pending?.abort();
    pending = null;
    visible = false;
    revealed = "";
    error = "";
  }

  onDestroy(hide);

  async function toggle() {
    if (visible || pending) return hide();
    error = "";
    if (!draft && stored) {
      const request = new AbortController();
      pending = request;
      try {
        const res = await session.request<{ client_secret: string }>(
          `oauth/client-secrets/${encodeURIComponent(editor.loadedID)}`,
          { method: "POST", headers: revisionHeaders(editor.revision), signal: request.signal, cache: "no-store" },
        );
        if (request.signal.aborted) return;
        if (!res.payload?.client_secret) throw new Error();
        revealed = res.payload.client_secret;
        timer = setTimeout(hide, 30_000);
      } catch (err) {
        if (!request.signal.aborted) {
          error = statusOf(err) === 412 ? "Client changed. Reload it to view the secret." : "Could not show the stored secret.";
        }
        return;
      } finally {
        if (pending === request) pending = null;
      }
    }
    visible = true;
  }

  const action = $derived(pending ? "Cancel reveal" : visible ? "Hide client secret" : "Show client secret");
</script>

<svelte:document onvisibilitychange={() => { if (document.hidden) hide(); }} />
<div class="min-w-0">
  <label class="stamp block" for="f-client-secret">Client secret</label>
  <div class="relative mt-1.5">
    <input
      id="f-client-secret"
      class="entry serial"
      style="padding-right: 2.25rem"
      type={visible ? "text" : "password"}
      autocomplete="new-password"
      spellcheck="false"
      autocapitalize="off"
      readonly={Boolean(revealed)}
      value={revealed || draft}
      placeholder={stored ? "••••••••••••" : "optional"}
      aria-describedby="client-secret-hint"
      oninput={(event) => {
        if (pending || !event.currentTarget.value) hide();
        error = "";
        editor.setString("client_secret", event.currentTarget.value);
      }}
    />
    <button
      type="button"
      class="absolute inset-y-0 right-0 grid w-8 place-items-center text-muted hover:text-ink disabled:opacity-40"
      aria-label={action}
      aria-pressed={visible}
      title={action}
      disabled={!draft && (!stored || restricted)}
      onclick={toggle}
    >
      <svg width="18" height="18" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" fill="none" aria-hidden="true">
        {#if pending}
          <path d="M6 6l12 12M6 18L18 6" />
        {:else}
          <path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12Z" />
          <circle cx="12" cy="12" r="3" />
          {#if visible}<path d="M3 3l18 18" />{/if}
        {/if}
      </svg>
    </button>
  </div>
  <p id="client-secret-hint" class="mt-1.5 text-[12px] leading-[1.5] text-muted" aria-live="polite">
    {#if error}<span class="text-seal">{error}</span>
    {:else if pending}Loading stored secret…
    {:else if revealed}Hidden automatically after 30 seconds. Hide it to enter a replacement.
    {:else if stored && restricted && !draft}Sign in with the configured admin permission to view this secret.
    {:else if stored}Leave blank to keep the stored secret. Enter a new value to replace it.
    {:else}Enter a secret for a confidential client.{/if}
  </p>
</div>
