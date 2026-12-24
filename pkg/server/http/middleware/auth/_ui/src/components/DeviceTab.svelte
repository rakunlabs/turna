<script lang="ts">
  import { onMount } from "svelte";

  import Instrument from "./ui/Instrument.svelte";
  import Section from "./ui/Section.svelte";
  import Seal from "./ui/Seal.svelte";
  import Serial from "./ui/Serial.svelte";
  import { docket, session, statusOf } from "../lib/state/session.svelte";
  import { around, errorOf, t } from "../lib/state/i18n.svelte";
  import { route } from "../lib/state/route.svelte";
  import { normalizeDeviceCode as normalize, deviceLookupCurrent } from "../lib/device-code";

  type DeviceInfo = { client_id: string; scope: string; status: string };

  /**
   * The one page a person may ever see of this console: they were shown a code
   * on a television or a terminal and sent here to say yes or no. The code entry
   * owns the page, and the request is named in full before either choice.
   */
  let userCode = $state("");
  let info = $state<DeviceInfo | null>(null);
  let working = $state<"" | "lookup" | "approve" | "deny">("");
  let notFound = $state(false);
  let settled = $state<"" | "approve" | "deny">("");
  /** The code whose request is on screen; only this one may be answered. */
  let lookedUp = $state("");

  const digits = $derived(userCode.replace(/[\s-]+/g, ""));
  const complete = $derived(digits.length === 8);
  const busy = $derived(working !== "");

  const scopes = $derived(
    (info?.scope ?? "")
      .split(/[\s,]+/)
      .map((scope) => scope.trim())
      .filter(Boolean),
  );

  const pending = $derived(info?.status === "pending");
  const statusText = $derived(
    info?.status === "approved" ? t("allowed") : info?.status === "denied" ? t("denied") : info?.status,
  );

  async function lookup() {
    if (!complete || busy) return;

    working = "lookup";
    notFound = false;
    settled = "";
    info = null;
    lookedUp = "";

    const code = normalize(userCode);
    try {
      const res = await session.request<DeviceInfo>(`device/${encodeURIComponent(code)}`);
      if (!deviceLookupCurrent(code, userCode)) return;
      info = res.payload;
      lookedUp = code;
    } catch (err) {
      if (!deviceLookupCurrent(code, userCode)) return;
      notFound = statusOf(err) === 404;
      // a missing code is explained under the field
      if (!notFound) docket.reject(errorOf(err));
    } finally {
      working = "";
    }
  }

  async function decide(action: "approve" | "deny") {
    if (busy || !lookedUp || !deviceLookupCurrent(lookedUp, userCode) || !pending) return;

    working = action;

    try {
      await session.request("device", {
        method: "POST",
        body: JSON.stringify({ user_code: lookedUp, action }),
      });

      settled = action;
      info = null;
      lookedUp = "";
      userCode = "";
    } catch (err) {
      docket.reject(errorOf(err));
    } finally {
      working = "";
    }
  }

  function again() {
    settled = "";
    notFound = false;
    info = null;
    lookedUp = "";
    userCode = "";
  }

  onMount(() => {
    // Arriving from the device's own link: the code is already in the URL.
    if (route.deviceUserCode) {
      userCode = normalize(route.deviceUserCode);
      route.deviceUserCode = "";
      void lookup();
    }
  });
</script>

<Instrument
  title={t("device_title")}
  note={t("device_note")}
>
  {#snippet custody()}
    <span class="stamp">{t("device_protocol")} · RFC 8628</span>
    <span class="serial stamp-raw">{session.apiBase}/device</span>
  {/snippet}

  {#if settled}
    <div class="max-w-[70ch] border border-rule bg-sheet px-6 py-10">
      <Seal state={settled === "approve" ? "endorsed" : "void"} size={15} />
      <p class="mt-4 text-[1.35rem] font-bold leading-[1.2] tracking-[-0.02em] text-ink">
        {settled === "approve" ? t("device_approved") : t("device_denied")}
      </p>
      <p class="mt-2.5 max-w-[56ch] text-[13.5px] leading-[1.6] text-muted">
        {settled === "approve"
          ? t("device_approved_note")
          : t("device_denied_note")}
      </p>
      <button type="button" class="act mt-7" onclick={again}>{t("device_again")}</button>
    </div>
  {:else}
    <Section title={t("device_code_title")} first>
      <div class="max-w-[26rem]">
        <label class="stamp block" for="device-user-code">{t("device_code_label")}</label>
        <input
          id="device-user-code"
          class="entry serial mt-3 text-[2.25rem] leading-[1.2] tracking-[0.18em] uppercase"
          placeholder="XXXX-XXXX"
          autocomplete="off"
          autocapitalize="characters"
          spellcheck="false"
          disabled={busy}
          aria-describedby="device-user-code-hint"
          aria-invalid={notFound || undefined}
          style={notFound ? "border-bottom-color: var(--w-seal)" : undefined}
          bind:value={userCode}
          oninput={() => {
            notFound = false;
            // A different code must be looked up again before it can be answered.
            if (lookedUp && normalize(userCode) !== lookedUp) {
              info = null;
              lookedUp = "";
            }
          }}
          onkeydown={(e) => {
            if (e.key === "Enter") void lookup();
          }}
        />

        {#if notFound}
          <p id="device-user-code-hint" class="mt-2.5 text-[13px] leading-[1.55] text-seal">
            {t("device_not_found")}
          </p>
        {:else}
          <p id="device-user-code-hint" class="mt-2.5 text-[13px] leading-[1.55] text-muted">
            {t("device_code_hint")}
          </p>
        {/if}

        <button
          type="button"
          class="act act-primary mt-6"
          disabled={!complete || busy}
          onclick={() => void lookup()}
        >
          {working === "lookup" ? t("device_looking_up") : t("device_lookup")}
        </button>
      </div>
    </Section>

    {#if info}
      <Section title={t("device_asking")}>
        {#snippet aside()}
          <Seal
            state={pending ? "held" : "void"}
            label={pending ? t("device_awaiting") : t("device_handled")}
          />
        {/snippet}

        <div class="max-w-[70ch]">
          <Serial value={info.client_id} size="md" />
          <p class="stamp mt-2">{t("device_client")}</p>

          <div class="mt-8">
            <p class="stamp">{t("device_access")}</p>
            {#if scopes.length === 0}
              <p class="mt-3 max-w-[62ch] text-[13px] leading-[1.6] text-muted">
                {t("device_no_scopes")}
              </p>
            {:else}
              <ul class="mt-3">
                {#each scopes as scope, i (i)}
                  <li class="serial border-b border-rule py-2 text-[13.5px] text-ink last:border-b-0">
                    {scope}
                  </li>
                {/each}
              </ul>
            {/if}
          </div>

          {#if pending}
            <p class="mt-8 max-w-[62ch] text-[13px] leading-[1.6] text-muted">
              {t("device_warning")}
            </p>

            <div class="mt-6 flex flex-wrap gap-3">
              <button
                type="button"
                class="act act-primary"
                disabled={busy}
                onclick={() => void decide("approve")}
              >
                {working === "approve" ? t("device_approving") : t("device_approve")}
              </button>
              <button
                type="button"
                class="act act-seal"
                disabled={busy}
                onclick={() => void decide("deny")}
              >
                {working === "deny" ? t("device_refusing") : t("device_refuse")}
              </button>
            </div>
          {:else}
            <p class="mt-8 max-w-[62ch] text-[13px] leading-[1.6] text-muted">
              {around("device_answered")[0]}<span class="text-ink">{statusText}</span>{around("device_answered")[1]}
            </p>
          {/if}
        </div>
      </Section>
    {/if}
  {/if}
</Instrument>
