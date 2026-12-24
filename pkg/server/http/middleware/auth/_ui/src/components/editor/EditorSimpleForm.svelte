<script lang="ts">
  import Section from "../ui/Section.svelte";
  import ClientSecretField from "./ClientSecretField.svelte";
  import TemporaryAccessPanel from "./TemporaryAccessPanel.svelte";
  import PasskeyPanel from "./PasskeyPanel.svelte";
  import FederatedIdentityPanel from "./FederatedIdentityPanel.svelte";
  import CodeStorePinned from "../CodeStorePinned.svelte";
  import ConfigPinned from "../ui/ConfigPinned.svelte";
  import HeldEntry from "../ui/HeldEntry.svelte";
  import LanguagePicker from "../ui/LanguagePicker.svelte";
  import { mailLanguages } from "../../lib/mails";
  import { session } from "../../lib/state/session.svelte";
  import { splitValues, validLDAPDuration } from "../../lib/records";
  import { editor } from "../../lib/state/editor.svelte";

  /**
   * The field view of the draft. Every control here writes straight into the
   * one document the raw exhibit shows — there is no second copy of the record
   * and no field that only exists in this form.
   */
  type Line = {
    label: string;
    value: string;
    set: (value: string) => void;
    placeholder?: string;
    hint?: string;
    type?: "text" | "number" | "password";
    min?: string;
    mono?: boolean;
    wide?: boolean;
    /**
     * Register the listed IDs point into. Each ID renders as a link under the
     * field: plain click opens that record here, Ctrl/Cmd click in a new tab.
     */
    linksTo?: "roles" | "permissions" | "ldap";
  };

  type Exhibit = {
    label: string;
    value: string;
    set: (value: string) => void;
    placeholder?: string;
    hint?: string;
    rows?: number;
    /** JSON documents are parsed on blur, so half-typed text is never rejected. */
    lazy?: boolean;
    /** Record key the lazy JSON is written to, for its parse error. */
    jsonKey?: string;
  };

  type Toggle = {
    label: string;
    on: boolean;
    set: (value: boolean) => void;
    hint?: string;
    /** True when the ON state widens what this instance accepts. */
    consequential?: boolean;
  };

  function slug(label: string) {
    return `f-${label
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-|-$/g, "")}`;
  }

  const namespace = $derived(editor.kind === "settings" ? editor.loadedID || editor.id : "");
  const codeStore = $derived(editor.getPathString(["code_store", "active"]).trim() || "database");
  const redisTLS = $derived(editor.getPathBool(["code_store", "redis", "tls", "enabled"]));
  const localUser = $derived(editor.getBool("local", true));
  const resources = $derived(editor.resources());

  function disableCleanup() {
    const record = editor.record();
    record.prune_groups = false;
    record.prune_roles = false;
    if (!validLDAPDuration(record.prune_after)) delete record.prune_after;
    editor.setRecord(record);
  }

  let mtlsCertPEM = $state("");
  let mtlsCertError = $state("");

  function certificateBytes(value: string) {
    const cleaned = value
      .replace(/-----BEGIN CERTIFICATE-----/g, "")
      .replace(/-----END CERTIFICATE-----/g, "")
      .replace(/\s+/g, "");
    if (!cleaned) throw new Error("Certificate is empty");

    const binary = atob(cleaned);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i += 1) {
      bytes[i] = binary.charCodeAt(i);
    }

    return bytes;
  }

  async function useMTLSCertificateFingerprint() {
    mtlsCertError = "";
    try {
      const digest = await crypto.subtle.digest("SHA-256", certificateBytes(mtlsCertPEM));
      const hex = Array.from(new Uint8Array(digest))
        .map((item) => item.toString(16).padStart(2, "0"))
        .join("");
      editor.setNestedString("details", "cert_fingerprint", hex);
      mtlsCertPEM = "";
    } catch (err) {
      mtlsCertError = err instanceof Error ? err.message : "Cannot read certificate";
    }
  }
</script>

{#snippet line(f: Line)}
  <div class={f.wide ? "min-w-0 sm:col-span-2" : "min-w-0"}>
    <label class="stamp block" for={slug(f.label)}>{f.label}</label>
    <HeldEntry
      id={slug(f.label)}
      type={f.type ?? "text"}
      min={f.min}
      mono={Boolean(f.mono)}
      placeholder={f.placeholder ?? ""}
      value={f.value}
      onvalue={(value) => f.set(value)}
    />
    {#if f.linksTo}
      {@const linkKind = f.linksTo}
      {@const ids = splitValues(f.value)}
      {#if ids.length > 0}
        <div class="mt-1.5 flex flex-wrap gap-x-3 gap-y-1">
          {#each ids as id, i (i)}
            <a
              href={`./#${linkKind}/${encodeURIComponent(id)}`}
              class="serial text-[12px] text-muted underline decoration-rule underline-offset-2 hover:text-ink hover:decoration-ink"
            >
              {id}
            </a>
          {/each}
        </div>
      {/if}
    {/if}
    {#if f.hint}
      <p class="mt-1.5 max-w-[62ch] text-[12px] leading-[1.5] text-muted">{f.hint}</p>
    {/if}
  </div>
{/snippet}

{#snippet exhibit(f: Exhibit)}
  <div class="min-w-0 sm:col-span-2">
    <label class="stamp block" for={slug(f.label)}>{f.label}</label>
    {#if f.lazy}
      {@const problem = f.jsonKey ? editor.invalidFields[f.jsonKey] : ""}
      <textarea
        id={slug(f.label)}
        class="exhibit mt-1.5"
        rows={f.rows ?? 6}
        placeholder={f.placeholder ?? ""}
        spellcheck="false"
        aria-invalid={problem ? true : undefined}
        style={problem ? "border-color: var(--w-seal)" : undefined}
        value={f.value}
        onchange={(event) => f.set(event.currentTarget.value)}
      ></textarea>
      {#if problem}
        <p class="mt-1.5 max-w-[70ch] text-[12px] leading-[1.5] text-seal" role="alert">
          {problem} — commit is held until it parses.
        </p>
      {/if}
    {:else}
      <HeldEntry
        id={slug(f.label)}
        multiline
        rows={f.rows ?? 6}
        placeholder={f.placeholder ?? ""}
        value={f.value}
        onvalue={(value) => f.set(value)}
      />
    {/if}
    {#if f.hint}
      <p class="mt-1.5 max-w-[70ch] text-[12px] leading-[1.5] text-muted">{f.hint}</p>
    {/if}
  </div>
{/snippet}

{#snippet toggle(f: Toggle)}
  <div class="min-w-0">
    <button
      type="button"
      role="switch"
      aria-checked={f.on}
      class="flex w-full cursor-pointer items-center gap-3 py-1 text-left"
      onclick={() => f.set(!f.on)}
    >
      <span
        class="relative inline-flex h-[18px] w-[34px] shrink-0 items-center border transition-colors duration-150
          {f.on
          ? f.consequential
            ? 'border-seal bg-seal'
            : 'border-carbon bg-carbon'
          : 'border-rule bg-transparent'}"
      >
        <span
          class="absolute top-[2px] h-[12px] w-[12px] transition-[left] duration-150 ease-[var(--ease-settle)]
            {f.on ? 'left-[19px] bg-white' : 'left-[2px] bg-faint'}"
        ></span>
      </span>
      <span class="min-w-0 text-[13.5px] leading-[1.45] text-ink">{f.label}</span>
    </button>
    {#if f.hint}
      <p class="ml-[46px] max-w-[62ch] text-[12px] leading-[1.5] text-muted">{f.hint}</p>
    {/if}
  </div>
{/snippet}

{#snippet note(text: string)}
  <p class="max-w-[70ch] text-[13px] leading-[1.6] text-muted sm:col-span-2">{text}</p>
{/snippet}

{#if editor.kind === "settings"}
  {#if namespace === "admin"}
    <Section title="Administration gate" note="Who is allowed to change this instance.">
      <div class="grid gap-6 sm:grid-cols-2">
        {@render line({
          label: "Admin permission",
          value: editor.getString("permission"),
          set: (value) => editor.setString("permission", value),
          placeholder: "turna.auth.admin",
          hint: "Matched against the permission ID or name carried on X-User. Leaving it empty keeps bootstrap compatibility — every authenticated request can administer auth.",
          wide: true,
        })}
        {@render toggle({
          label: "Allow missing X-User break-glass admin",
          on: editor.getBool("allow_missing_x_user", true),
          set: (value) => editor.setBool("allow_missing_x_user", value),
          consequential: true,
          hint: "Requests without a session chain are treated as administrators.",
        })}
        {@render note(
          "Use break-glass only while the auth route is not publicly exposed. With it on, removing the session chain in front of this instance lets direct requests administer auth.",
        )}
      </div>
    </Section>
  {:else if namespace === "cache"}
    <Section title="Convergence" note="How this instance notices writes made on another one.">
      <div class="grid gap-6 sm:grid-cols-2">
        {@render line({
          label: "Poll interval",
          value: editor.getPathString(["poll_interval"]),
          set: (value) => editor.setPathValue(["poll_interval"], value),
          placeholder: "5s",
          hint: "How often this instance re-reads the auth version.",
        })}

        {#if !session.codeStorePinned}
        <div class="min-w-0">
          <label class="stamp block" for="code-store">OAuth code store</label>
          <select
            id="code-store"
            class="entry mt-1.5"
            value={codeStore}
            onchange={(event) => editor.setPathValue(["code_store", "active"], event.currentTarget.value)}
          >
            <option value="database">database</option>
            <option value="memory">memory</option>
            <option value="redis">redis</option>
          </select>
          <p class="mt-1.5 max-w-[62ch] text-[12px] leading-[1.5] text-muted">
            Database is shared through PostgreSQL by default. Redis is also shared; memory only works
            when a single instance serves every step.
          </p>
        </div>
        {/if}
      </div>
    </Section>

    {#if session.codeStorePinned}
      <Section title="OAuth code store">
        <CodeStorePinned />
      </Section>
    {:else if codeStore === "redis"}
      <Section title="Redis" note="Connection used for the shared code store.">
        <div class="grid gap-6 sm:grid-cols-2">
          {@render line({
            label: "Redis addresses",
            value: editor.getPathList(["code_store", "redis", "address"]),
            set: (value) => editor.setPathList(["code_store", "redis", "address"], value),
            placeholder: "127.0.0.1:6379",
            hint: "Comma separated bootstrap addresses. Cluster mode is detected automatically unless forced below.",
            mono: true,
            wide: true,
          })}
          {@render line({
            label: "Key prefix",
            value: editor.getPathString(["code_store", "key_prefix"]),
            set: (value) => editor.setPathValue(["code_store", "key_prefix"], value),
            placeholder: "none",
            hint: "Namespaces the Redis keys. Empty keeps plain code_… keys; a login sharing this Redis needs the same store.key_prefix.",
            mono: true,
            wide: true,
          })}
          {@render line({
            label: "Redis username",
            value: editor.getPathString(["code_store", "redis", "username"]),
            set: (value) => editor.setPathValue(["code_store", "redis", "username"], value),
            placeholder: "optional",
          })}
          {@render line({
            label: "Redis password",
            type: "password",
            value: editor.getPathString(["code_store", "redis", "password"]),
            set: (value) => editor.setPathValue(["code_store", "redis", "password"], value),
            placeholder: "optional",
          })}
          {@render line({
            label: "Client name",
            value: editor.getPathString(["code_store", "redis", "client_name"]),
            set: (value) => editor.setPathValue(["code_store", "redis", "client_name"], value),
            placeholder: "turna-auth",
          })}
          {@render toggle({
            label: "Redis Cluster",
            on: editor.getPathBool(["code_store", "redis", "cluster"]),
            set: (value) => editor.setPathValue(["code_store", "redis", "cluster"], value),
          })}
          {@render toggle({
            label: "Google Cloud IAM",
            on: editor.getPathBool(["code_store", "redis", "gcp_iam"]),
            set: (value) => editor.setPathValue(["code_store", "redis", "gcp_iam"], value),
          })}
          {@render toggle({
            label: "Redis TLS",
            on: redisTLS,
            set: (value) => editor.setPathValue(["code_store", "redis", "tls", "enabled"], value),
          })}

          {#if redisTLS}
            {@render line({
              label: "TLS CA file",
              value: editor.getPathString(["code_store", "redis", "tls", "ca_file"]),
              set: (value) => editor.setPathValue(["code_store", "redis", "tls", "ca_file"], value),
              placeholder: "optional",
              mono: true,
            })}
            {@render line({
              label: "TLS cert file",
              value: editor.getPathString(["code_store", "redis", "tls", "cert_file"]),
              set: (value) => editor.setPathValue(["code_store", "redis", "tls", "cert_file"], value),
              placeholder: "optional",
              mono: true,
            })}
            {@render line({
              label: "TLS key file",
              value: editor.getPathString(["code_store", "redis", "tls", "key_file"]),
              set: (value) => editor.setPathValue(["code_store", "redis", "tls", "key_file"], value),
              placeholder: "optional",
              mono: true,
            })}
          {/if}
        </div>
      </Section>
    {/if}
  {:else if namespace === "device"}
    <Section title="Device flow" note="The browserless grant used by CLIs and set-top devices.">
      <div class="grid gap-6 sm:grid-cols-2">
        {@render toggle({
          label: "Disable device flow",
          on: editor.getBool("disabled"),
          set: (value) => editor.setBool("disabled", value),
          hint: "Device authorization requests are refused while this is on.",
        })}
        {@render line({
          label: "Code lifetime",
          value: editor.getString("code_lifetime"),
          set: (value) => editor.setString("code_lifetime", value),
          placeholder: "10m",
          hint: "How long a user has to approve a pending device.",
        })}
        {@render line({
          label: "Poll interval (seconds)",
          value: String(editor.getPathNumber(["interval"], 5)),
          set: (value) => editor.setPathNumber(["interval"], value),
          type: "number",
          min: "1",
          hint: "How often the device may ask whether it has been approved.",
        })}
        {@render line({
          label: "Verification URI",
          value: editor.getString("verification_uri"),
          set: (value) => editor.setString("verification_uri", value),
          placeholder: "default: <prefix>/ui/device",
          hint: "Shown to the person approving the device. Empty uses this instance's own page.",
          wide: true,
        })}
      </div>
    </Section>
  {:else if namespace === "token_exchange"}
    <Section title="Token exchange" note="RFC 8693 exchange of one token for another.">
      <div class="grid gap-6 sm:grid-cols-2">
        {@render toggle({
          label: "Disable token exchange",
          on: editor.getBool("disabled"),
          set: (value) => editor.setBool("disabled", value),
          hint: "Exchange requests are refused while this is on.",
        })}
      </div>
    </Section>
  {:else if namespace === "totp"}
    <Section title="TOTP" note="Time-based one-time codes as a second factor.">
      <div class="grid gap-6 sm:grid-cols-2">
        {@render toggle({
          label: "Disable TOTP",
          on: editor.getBool("disabled"),
          set: (value) => editor.setBool("disabled", value),
          hint: "Enrolment and verification both stop while this is on.",
        })}
        {@render line({
          label: "Issuer",
          value: editor.getString("issuer"),
          set: (value) => editor.setString("issuer", value),
          placeholder: "Turna Auth",
          hint: "The name authenticator apps show beside the code.",
        })}
        {@render line({
          label: "Skew periods",
          value: String(editor.getPathNumber(["skew"], 1)),
          set: (value) => editor.setPathNumber(["skew"], value),
          type: "number",
          min: "0",
          hint: "How many 30-second steps either side of now are still accepted.",
        })}
      </div>
    </Section>
  {/if}
{:else if editor.kind === "clients"}
  <Section
    title="Credentials"
    note="What this client presents at the token endpoint. A client ID that is an HTTPS URL (OAuth Client ID Metadata Document, e.g. Claude Code) is fetched live; a record saved under that URL only overlays allowed resources, scopes, skip consent and roles claim — redirect URIs stay in the live document."
  >
    <div class="grid gap-6 sm:grid-cols-2">
      {#key JSON.stringify([editor.loadedID, editor.revision, editor.id.trim() === editor.loadedID])}
        <ClientSecretField />
      {/key}
      {@render line({
        label: "Scopes",
        value: editor.getList("scope"),
        set: (value) => editor.setList("scope", value),
        placeholder: "openid, profile",
        hint: "Comma or newline separated.",
      })}
      {@render exhibit({
        label: "Redirect / whitelist URLs",
        value: editor.getLines("whitelist_urls"),
        set: (value) => editor.setList("whitelist_urls", value),
        placeholder: "https://app.example.com/callback",
        rows: 4,
        hint: "One per line. Empty allows any non-empty redirect URI.",
      })}
      {@render exhibit({
        label: "Allowed resources",
        value: editor.getLines("resources"),
        set: (value) => editor.setList("resources", value),
        placeholder: "https://app.example.com/krabby/mcp",
        rows: 4,
        hint: "RFC 8707 resource indicators this client may request (one per line, prefix match). Empty allows any resource. Granted resources become token audiences (aud).",
      })}
      {@render toggle({
        label: "Skip consent",
        on: editor.getBool("skip_consent"),
        set: (value) => editor.setBool("skip_consent", value),
        hint: "Auto-approve authorization requests after login. Enable only for trusted first-party clients.",
        consequential: true,
      })}
    </div>
  </Section>
{:else if editor.kind === "providers"}
  <Section title="Upstream client" note="How this instance identifies itself to the provider.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Upstream client ID",
        value: editor.getString("client_id"),
        set: (value) => editor.setString("client_id", value),
        placeholder: "turna",
      })}
      {@render line({
        label: "Upstream client secret",
        type: "password",
        hint: "Write-only. Leave blank to keep the stored secret; enter a new value to replace it.",
        value: editor.getString("client_secret"),
        set: (value) => editor.setString("client_secret", value),
        placeholder: "change-me",
      })}
      {@render line({
        label: "Scopes",
        value: editor.getList("scopes"),
        set: (value) => editor.setList("scopes", value),
        placeholder: "openid, profile, email",
      })}
    </div>
  </Section>

  <Section title="Endpoints" note="Taken from the provider's own discovery document.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Auth URL",
        value: editor.getString("auth_url"),
        set: (value) => editor.setString("auth_url", value),
        placeholder: "https://idp.example.com/auth",
        mono: true,
      })}
      {@render line({
        label: "Token URL",
        value: editor.getString("token_url"),
        set: (value) => editor.setString("token_url", value),
        placeholder: "https://idp.example.com/token",
        mono: true,
      })}
      {@render line({
        label: "Cert / JWKS URL",
        value: editor.getString("cert_url"),
        set: (value) => editor.setString("cert_url", value),
        placeholder: "https://idp.example.com/certs",
        mono: true,
      })}
      {@render line({
        label: "Userinfo URL",
        value: editor.getString("userinfo_url"),
        set: (value) => editor.setString("userinfo_url", value),
        placeholder: "optional",
        mono: true,
      })}
      {@render line({
        label: "Introspect URL",
        value: editor.getString("introspect_url"),
        set: (value) => editor.setString("introspect_url", value),
        placeholder: "optional",
        mono: true,
      })}
      {@render line({
        label: "Revocation URL",
        value: editor.getString("revocation_url"),
        set: (value) => editor.setString("revocation_url", value),
        placeholder: "optional",
        mono: true,
      })}
      {@render line({
        label: "Logout URL",
        value: editor.getString("logout_url"),
        set: (value) => editor.setString("logout_url", value),
        placeholder: "optional",
        mono: true,
        wide: true,
      })}
    </div>
  </Section>

  <Section
    title="Auto-register and role mapping"
    note="What happens the first time somebody arrives from this provider."
  >
    <div class="grid gap-6 sm:grid-cols-2">
      {@render toggle({
        label: "Register unknown users on first login",
        on: editor.getPathBool(["claim_mapping", "register"]),
        set: (value) => editor.setPathValue(["claim_mapping", "register"], value),
        consequential: true,
        hint: "A first-time login creates a non-local user from the provider claims.",
      })}
      {@render toggle({
        label: "Resolve roles via LDAP group maps",
        on: editor.getPathBool(["claim_mapping", "use_lmap"]),
        set: (value) => editor.setPathValue(["claim_mapping", "use_lmap"], value),
      })}
      {@render toggle({
        label: "Require a verified email",
        on: editor.getPathBool(["claim_mapping", "require_email_verified"]),
        set: (value) => editor.setPathValue(["claim_mapping", "require_email_verified"], value),
        hint: "When the login alias is the email claim, refuse it unless the provider reports email_verified.",
      })}
      {@render toggle({
        label: "Attach to existing local accounts",
        on: editor.getPathBool(["claim_mapping", "link_local_users"]),
        set: (value) => editor.setPathValue(["claim_mapping", "link_local_users"], value),
        consequential: true,
        hint: "Lets a first login sign in as the local (password) account with the same alias. Only for providers you trust to own those addresses.",
      })}
      {@render line({
        label: "Subject claim",
        value: editor.getPathString(["claim_mapping", "subject_claim"]),
        set: (value) => editor.setPathValue(["claim_mapping", "subject_claim"], value),
        placeholder: "sub",
        mono: true,
        hint: "Stable account id each login is linked by. \"-\" turns linking off.",
      })}
      {@render line({
        label: "Roles claim",
        value: editor.getPathString(["claim_mapping", "roles_claim"]),
        set: (value) => editor.setPathValue(["claim_mapping", "roles_claim"], value),
        placeholder: "groups / realm_access.roles",
        mono: true,
        wide: true,
      })}
      {@render note(
        "Map claim values to roles through LDAP group maps, or through role_map in the raw document.",
      )}
    </div>
  </Section>
{:else if editor.kind === "saml"}
  <Section title="Identity provider" note="Where the assertions come from.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "IdP metadata URL",
        value: editor.getString("metadata_url"),
        set: (value) => editor.setString("metadata_url", value),
        placeholder: "https://idp.example.com/metadata",
        mono: true,
        wide: true,
      })}
      {@render line({
        label: "SP entity ID",
        value: editor.getString("entity_id"),
        set: (value) => editor.setString("entity_id", value),
        placeholder: "optional",
      })}
      {@render line({
        label: "Alias attribute",
        value: editor.getString("alias_attribute"),
        set: (value) => editor.setString("alias_attribute", value),
        placeholder: "email / NameID fallback",
        hint: "Which assertion attribute becomes the login alias.",
      })}
      {@render toggle({
        label: "Sign authnrequests",
        on: editor.getBool("sign_requests"),
        set: (value) => editor.setBool("sign_requests", value),
      })}
      {@render exhibit({
        label: "Inline IdP metadata XML",
        value: editor.getString("metadata_xml"),
        set: (value) => editor.setString("metadata_xml", value),
        placeholder: "optional; takes precedence over the metadata URL",
        rows: 8,
      })}
      {@render exhibit({
        label: "Claim mapping JSON",
        value: editor.getJSON("claim_mapping"),
        set: (value) => editor.setJSON("claim_mapping", value),
        lazy: true,
        jsonKey: "claim_mapping",
        rows: 8,
        placeholder: '{\n  "roles_claim": "groups",\n  "use_lmap": true,\n  "role_map": {},\n  "register": true,\n  "link_local_users": false,\n  "subject_claim": ""\n}',
        hint: "Maps SAML assertion attributes onto synced roles. role_map values are role names or IDs. Logins are linked by a persistent NameID (or subject_claim); link_local_users allows attaching to local accounts.",
      })}
      {@render note(
        `Register this provider's SP metadata at ${session.oauthBase}/saml/${encodeURIComponent(editor.id.trim() || "provider")}/metadata. Less common SAML options live in the raw document.`,
      )}
    </div>
  </Section>
{:else if editor.kind === "ldap"}
  {@const ldapStatic = session.instanceConfig?.ldap}
  {@const bindMode = editor.getNestedString("bind", "mode") || "simple"}
  {@const ldapID = editor.loadedID || editor.id.trim()}
  {@const ldapKey = editor.getString("key").trim() || ldapID}
  {@const keyPeers = (ldapStatic?.sources ?? []).filter((s) => s.key === ldapKey)}
  <Section
    title="Source key"
    note="Configs with the same key serve the same people: a login is checked against each of them, one of them syncs."
  >
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Key",
        value: editor.getString("key"),
        set: (value) => editor.setString("key", value),
        placeholder: ldapID || "defaults to the config id",
        mono: true,
        hint: "Written to users as their LDAP source. Give separate directories with the same users one key; empty uses the config id.",
      })}
    </div>
    {#if ldapStatic && keyPeers.length > 0}
      <dl class="mt-6 grid gap-x-8 gap-y-2 sm:grid-cols-[12rem_minmax(0,1fr)]">
        {#each keyPeers as peer (peer.id)}
          <dt class="serial text-[12.5px] {peer.id === ldapID ? 'text-ink' : 'text-muted'}">{peer.id}</dt>
          <dd class="stamp text-[12px] {peer.enabled ? 'text-ink' : 'text-muted'}">
            {#if !peer.enabled}
              not used on this instance
            {:else if peer.syncs}
              login · syncs this key here
            {:else}
              login only
            {/if}
          </dd>
        {/each}
      </dl>
      {#if keyPeers.length > 1 && !keyPeers.some((p) => p.syncs)}
        <p class="mt-3 max-w-[70ch] text-[12px] leading-[1.6] text-caution">
          No config of this key runs the periodic sync on this instance; another instance has to, or
          the users' roles of this key go stale.
        </p>
      {/if}
    {/if}
  </Section>
  <Section title="Directory" note="The connection used for password checks and group sync.">
    {#if ldapStatic?.addr}
      <div class="mb-6">
        <ConfigPinned
          configKey="ldap.addr"
          rows={[
            { label: "Connects to", value: ldapStatic.addr },
            {
              label: "Stored address",
              value: editor.getString("addr") || "—",
              muted: true,
            },
          ]}
        >
          This instance connects the primary LDAP config (lowest priority) to the address from its
          config file; the stored address of that config is not used here. Other configs keep their
          own address.
        </ConfigPinned>
      </div>
    {/if}
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "LDAP address",
        value: editor.getString("addr"),
        set: (value) => editor.setString("addr", value),
        placeholder: "ldap://ldap.example.com:389",
        mono: true,
      })}
      {@render line({
        label: "Sync duration",
        value: editor.getString("sync_duration"),
        set: (value) => editor.setString("sync_duration", value),
        placeholder: "10m",
        hint: "How often the directory is re-read.",
      })}
      {@render line({
        label: "Profile sync duration",
        value: editor.getString("profile_sync_duration"),
        set: (value) => editor.setString("profile_sync_duration", value),
        placeholder: "Optional, e.g. 24h",
        hint: "Refresh names, email, UID and aliases on the next full sync after this interval. Leave blank to only fill missing identity fields during regular syncs.",
      })}
      {@render line({
        label: "Priority",
        type: "number",
        value: String(editor.getPathNumber(["priority"], 0)),
        set: (value) => editor.setPathNumber(["priority"], value),
        placeholder: "0",
        hint: "Lower runs first. The lowest is the primary config; new users are tried against configs in this order.",
      })}
      <div class="min-w-0">
        <label class="stamp block" for="ldap-bind-mode">Bind mode</label>
        <select
          id="ldap-bind-mode"
          class="entry mt-1.5"
          value={bindMode}
          onchange={(event) => editor.setNestedString("bind", "mode", event.currentTarget.value)}
        >
          <option value="simple">simple</option>
          <option value="anonymous">anonymous</option>
          <option value="unauthenticated">unauthenticated</option>
        </select>
        <p class="mt-1.5 max-w-[62ch] text-[12px] leading-[1.5] text-muted">
          {#if bindMode === "anonymous"}
            Connects with an empty DN and password; the username and password below are ignored.
          {:else if bindMode === "unauthenticated"}
            Sends the username with an empty password. Most servers reject this unless explicitly allowed.
          {:else}
            Username and password. An empty username with a password is sent as is, like
            <code>ldapsearch -D "" -w any</code>.
          {/if}
        </p>
      </div>
      <div class="hidden sm:block"></div>
      {#if bindMode !== "anonymous"}
        {@render line({
          label: "Bind username",
          value: editor.getNestedString("bind", "username"),
          set: (value) => editor.setNestedString("bind", "username", value),
          placeholder: "cn=readonly,dc=example,dc=com",
          mono: true,
        })}
      {/if}
      {#if bindMode === "simple"}
        {@render line({
          label: "Bind password",
          type: "password",
          hint: "Write-only. Leave blank to keep the stored password.",
          value: editor.getNestedString("bind", "password"),
          set: (value) => editor.setNestedString("bind", "password", value),
          placeholder: "change-me",
        })}
      {/if}
      {@render line({
        label: "User base DN",
        value: editor.getString("user_base_dn"),
        set: (value) => editor.setString("user_base_dn", value),
        placeholder: "ou=people,dc=example,dc=com",
        mono: true,
        wide: true,
      })}
    </div>
  </Section>

  <Section title="Groups" note="The first group filter only — add further filters in the raw document.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Group base DN",
        value: editor.getFirstString("groups", "base_dn"),
        set: (value) => editor.setFirstString("groups", "base_dn", value),
        placeholder: "ou=groups,dc=example,dc=com",
        mono: true,
      })}
      {@render line({
        label: "Group filter",
        value: editor.getFirstString("groups", "filter"),
        set: (value) => editor.setFirstString("groups", "filter", value),
        placeholder: "(objectClass=groupOfUniqueNames)",
        mono: true,
      })}
      {@render line({
        label: "Group attributes",
        value: editor.getFirstList("groups", "attributes"),
        set: (value) => editor.setFirstList("groups", "attributes", value),
        placeholder: "cn, uniqueMember, description",
        mono: true,
        wide: true,
      })}
      {@render toggle({
        label: "Disable sync",
        on: editor.getBool("disable_sync"),
        set: (value) => editor.setBool("disable_sync", value),
        hint: "Only the periodic sync stops; a manual sync still reads this directory. With a shared key, another config of the key syncs instead.",
      })}
      {@render toggle({
        label: "Disable group mapping",
        on: editor.getBool("disable_groups"),
        set: (value) => {
          if (value && !validLDAPDuration(editor.record().prune_after)) disableCleanup();
          editor.setBool("disable_groups", value);
        },
        hint: "Groups are never read from this directory: no group maps, no sync roles, no full sync. Its users keep the sync roles they have; passwords are still checked here.",
      })}
      {@render toggle({
        label: "Disable user registration",
        on: editor.getBool("disable_register"),
        set: (value) => editor.setBool("disable_register", value),
        hint: "No new users are created from this directory. Users that already exist still log in through it; unknown users are tried against the next config.",
      })}
    </div>
    {#if ldapStatic?.disable_sync}
      <div class="mt-6">
        <ConfigPinned configKey="ldap.disable_sync">
          This instance never runs the periodic LDAP sync, whatever this config says; other instances
          do. The manual sync action still works here.
        </ConfigPinned>
      </div>
    {/if}
  </Section>

  {#if !editor.getBool("disable_groups")}
    <Section title="Cleanup" note="Only full syncs can remove records. User access still follows group membership immediately at sync.">
      <div class="grid gap-6 sm:grid-cols-2">
        {@render toggle({
          label: "Remove missing group maps",
          on: editor.getBool("prune_groups"),
          set: (value) => {
            if (value) editor.setBool("prune_groups", true);
            else disableCleanup();
          },
          hint: "Only unchanged maps created by LDAP are eligible. Shared maps stay until every source confirms removal.",
        })}
        {#if editor.getBool("prune_groups")}
          {@render toggle({
            label: "Remove unused LDAP roles",
            on: editor.getBool("prune_roles"),
            set: (value) => editor.setBool("prune_roles", value),
            hint: "Keep manually created, edited or assigned roles when removing a map.",
          })}
          {@render line({
            label: "Removal delay",
            value: editor.getString("prune_after"),
            set: (value) => editor.setString("prune_after", value),
            placeholder: "24h",
            hint: "A later full sync must confirm the group is still missing after this interval. Defaults to 24h.",
          })}
        {/if}
      </div>
    </Section>
  {/if}
{:else if editor.kind === "users"}
  <Section title="Identity" note="What this person logs in with and how they are named.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: `Aliases / login IDs${editor.loadedID ? "" : " *"}`,
        value: editor.getList("alias"),
        set: (value) => editor.setList("alias", value),
        placeholder: "user@example.com, user",
        hint: "Every alias is a working login identifier. Comma or newline separated. Include the email address as an alias — email login and password reset look the user up by alias, not by the Email field.",
        wide: true,
      })}
      {@render line({
        label: `Name${editor.isNew && localUser ? " *" : ""}`,
        value: editor.getNestedString("details", "name"),
        set: (value) => editor.setNestedString("details", "name", value),
        placeholder: "User Name",
      })}
      {@render line({
        label: "Email",
        value: editor.getNestedString("details", "email"),
        set: (value) => editor.setNestedString("details", "email", value),
        placeholder: "user@example.com",
        hint: "Also add it to the aliases, otherwise it cannot be used to log in.",
      })}
      {@render line({
        label: "Uid",
        value: editor.getNestedString("details", "uid"),
        set: (value) => editor.setNestedString("details", "uid", value),
        placeholder: "user",
      })}
      <LanguagePicker
        label="Language"
        languages={mailLanguages("email")}
        empty="Not set"
        hint="For the mails to this person, also released as the locale claim. Not set follows the sign-in page."
        bind:value={
          () => editor.getNestedString("details", "locale"),
          (value) => editor.setPathValue(["details", "locale"], value || undefined)
        }
      />
      {@render toggle({
        label: "Local user",
        on: localUser,
        set: (value) => editor.setLocalUser(value),
        hint: "Local users sign in with a stored password. Turning this off makes the account authenticate upstream only; a password already stored is kept but no longer used.",
      })}
      {#if localUser}
        {@render line({
          label: `Password${editor.loadedID ? "" : " *"}`,
          value: editor.getNestedString("details", "password"),
          set: (value) => editor.setNestedString("details", "password", value),
          placeholder: editor.loadedID ? "leave empty to keep the existing password" : "initial password",
          hint: "Stored bcrypt hashed; it is never read back.",
        })}
      {:else}
        {@render line({
          label: "LDAP source",
          value: editor.getNestedString("details", "ldap_source"),
          set: (value) => editor.setNestedString("details", "ldap_source", value),
          placeholder: "not assigned",
          mono: true,
          linksTo: "ldap",
          hint: "The LDAP source key of this user: its password is checked against every config with this key. Empty, or a key no config has, means every config is tried in priority order and the first that accepts the password takes the user over.",
        })}
        {@render line({
          label: "LDAP DN",
          value: editor.getNestedString("details", "ldap_dn"),
          set: (value) => editor.setNestedString("details", "ldap_dn", value),
          placeholder: "—",
          mono: true,
          hint: "Written by LDAP sync.",
        })}
      {/if}
    </div>
  </Section>

  <Section title="Standing access" note="Grants that do not expire.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Role IDs",
        value: editor.getList("role_ids"),
        set: (value) => editor.setList("role_ids", value),
        placeholder: "admin, operator",
        mono: true,
        linksTo: "roles",
      })}
      {@render line({
        label: "Sync role IDs",
        value: editor.getList("sync_role_ids"),
        set: (value) => editor.setList("sync_role_ids", value),
        placeholder: "ldap-admin",
        mono: true,
        hint: "Written by LDAP sync; edits here are overwritten on the next sync.",
        linksTo: "roles",
      })}
      {@render line({
        label: "Permission IDs",
        value: editor.getList("permission_ids"),
        set: (value) => editor.setList("permission_ids", value),
        placeholder: "read-api",
        mono: true,
        linksTo: "permissions",
      })}
      {@render toggle({
        label: "Active",
        on: editor.getBool("is_active", true),
        set: (value) => editor.setBool("is_active", value),
        hint: "Turning this off stops every login and every token for this user on the next request.",
      })}
    </div>
  </Section>
{:else if editor.kind === "service-accounts"}
  <Section title="Identity" note="The machine identity used for client_credentials.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: `Aliases / client IDs${editor.loadedID ? "" : " *"}`,
        value: editor.getList("alias"),
        set: (value) => editor.setList("alias", value),
        placeholder: "my-service",
        hint: "The first alias becomes the client ID.",
        wide: true,
      })}
      {@render line({
        label: `Name${editor.loadedID ? "" : " *"}`,
        value: editor.getNestedString("details", "name"),
        set: (value) => editor.setNestedString("details", "name", value),
        placeholder: "my-service",
      })}
      {@render line({
        label: "Description",
        value: editor.getString("description"),
        set: (value) => editor.setString("description", value),
        placeholder: "optional",
      })}
      {@render line({
        label: `Client secret${
          editor.loadedID ||
          editor.getNestedString("details", "secret") ||
          editor.getNestedString("details", "cert_fingerprint") ||
          editor.getNestedString("details", "cert_subject")
            ? ""
            : " *"
        }`,
        value: editor.getNestedString("details", "secret"),
        type: "password",
        set: (value) => editor.setNestedString("details", "secret", value),
        placeholder: "optional for mTLS-only clients",
        hint: editor.loadedID
          ? "Write-only. Leave blank to keep the stored secret; enter a new value to rotate it."
          : "Either a secret or an mTLS certificate binding is required.",
      })}
      {@render line({
        label: "Default scope",
        value: editor.getNestedString("details", "scope"),
        set: (value) => editor.setNestedString("details", "scope", value),
        placeholder: "openid profile",
      })}
    </div>
  </Section>

  <Section
    title="mTLS certificate"
    note="With global mTLS enabled this account can use grant_type=client_credentials without a secret, as long as the presented certificate matches one of these fields."
  >
    {#snippet aside()}
      <span class="stamp">client_id = first alias</span>
    {/snippet}

    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Cert sha256 fingerprint",
        value: editor.getNestedString("details", "cert_fingerprint"),
        set: (value) => editor.setNestedString("details", "cert_fingerprint", value),
        placeholder: "lowercase sha256 hex",
        mono: true,
        wide: true,
      })}
      {@render line({
        label: "Cert subject",
        value: editor.getNestedString("details", "cert_subject"),
        set: (value) => editor.setNestedString("details", "cert_subject", value),
        placeholder: "CN=my-client,O=Example",
        mono: true,
        wide: true,
      })}

      <div class="min-w-0 sm:col-span-2">
        <label class="stamp block" for="mtls-pem">Paste a PEM certificate to read its fingerprint</label>
        <textarea
          id="mtls-pem"
          class="exhibit mt-1.5"
          rows={5}
          spellcheck="false"
          placeholder={"-----BEGIN CERTIFICATE-----\n..."}
          bind:value={mtlsCertPEM}
        ></textarea>
        {#if mtlsCertError}
          <p class="mt-1.5 max-w-[62ch] text-[12px] leading-[1.5] text-seal">
            {mtlsCertError} — paste the whole PEM block, including the BEGIN and END lines.
          </p>
        {/if}
        <button
          type="button"
          class="act mt-3"
          disabled={!mtlsCertPEM.trim()}
          onclick={() => void useMTLSCertificateFingerprint()}
        >
          Use cert fingerprint
        </button>
      </div>
    </div>
  </Section>

  <Section title="Standing access" note="Grants that do not expire.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Role IDs",
        value: editor.getList("role_ids"),
        set: (value) => editor.setList("role_ids", value),
        placeholder: "service-role",
        mono: true,
        linksTo: "roles",
      })}
      {@render line({
        label: "Sync role IDs",
        value: editor.getList("sync_role_ids"),
        set: (value) => editor.setList("sync_role_ids", value),
        placeholder: "ldap-service-role",
        mono: true,
        hint: "Written by LDAP sync; edits here are overwritten on the next sync.",
        linksTo: "roles",
      })}
      {@render line({
        label: "Permission IDs",
        value: editor.getList("permission_ids"),
        set: (value) => editor.setList("permission_ids", value),
        placeholder: "service-read",
        mono: true,
        linksTo: "permissions",
      })}
      {@render toggle({
        label: "Active",
        on: editor.getBool("is_active", true),
        set: (value) => editor.setBool("is_active", value),
        hint: "Turning this off stops every token issued for this account on the next request.",
      })}
    </div>
  </Section>
{:else if editor.kind === "roles"}
  <Section title="Role" note="Roles bundle permissions and can contain other roles.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Role name",
        value: editor.getString("name"),
        set: (value) => editor.setString("name", value),
        placeholder: "my-role",
      })}
      {@render line({
        label: "Description",
        value: editor.getString("description"),
        set: (value) => editor.setString("description", value),
        placeholder: "optional",
      })}
      {@render line({
        label: "Permission IDs",
        value: editor.getList("permission_ids"),
        set: (value) => editor.setList("permission_ids", value),
        placeholder: "read-api, write-api",
        mono: true,
        linksTo: "permissions",
      })}
      {@render line({
        label: "Included role IDs",
        value: editor.getList("role_ids"),
        set: (value) => editor.setList("role_ids", value),
        placeholder: "base-role",
        mono: true,
        hint: "Everything those roles carry is carried by this one.",
        linksTo: "roles",
      })}
      {@render exhibit({
        label: "Data JSON",
        value: editor.getJSON("data"),
        set: (value) => editor.setJSON("data", value),
        lazy: true,
        jsonKey: "data",
        rows: 6,
        placeholder: '{\n  "tenant": "default"\n}',
        hint: "A JSON object stored as role.data.",
      })}
    </div>
  </Section>
{:else if editor.kind === "permissions"}
  <Section title="Permission" note="What this permission is called.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render line({
        label: "Permission name",
        value: editor.getString("name"),
        set: (value) => editor.setString("name", value),
        placeholder: "my-permission",
      })}
      {@render line({
        label: "Description",
        value: editor.getString("description"),
        set: (value) => editor.setString("description", value),
        placeholder: "optional",
      })}
    </div>

	<div class="mt-6 border-t border-rule pt-5">
	  {@render toggle({
	    label: "Make these resources public",
	    on: editor.getBool("public"),
	    set: (value) => editor.setBool("public", value),
	    consequential: true,
	    hint: "Anonymous requests and every signed-in user may access matching resources. Host, path, method and excluded-resource rules below still apply.",
	  })}
	</div>
  </Section>

  <Section
    title="Resources"
    note="Host, path and method patterns this permission matches. A permission with no resources matches nothing."
  >
    {#snippet aside()}
      <button type="button" class="act" onclick={() => editor.addResource()}>Add resource</button>
    {/snippet}

    {#if resources.length === 0}
      <p class="border border-dashed border-rule px-6 py-10 text-center text-[13px] text-muted">
        No resources yet — this permission grants nothing until one is added.
      </p>
    {:else}
      <ul class="border border-rule bg-sheet">
        {#each resources as _, i (i)}
          {@const exclusions = editor.excludedResources(i)}
          <li class="border-b border-rule last:border-b-0">
            <div class="flex items-center justify-between gap-4 border-b border-rule px-4 py-2">
              <span class="stamp stamp-ink">Resource {String(i + 1).padStart(2, "0")}</span>
              <button
                type="button"
                class="act act-quiet text-seal hover:bg-seal/10 hover:text-seal"
                onclick={() => editor.removeResource(i)}
              >
                Remove
              </button>
            </div>
            <div class="grid gap-6 px-4 py-4 sm:grid-cols-3">
              <div class="min-w-0">
                <label class="stamp block" for="resource-hosts-{i}">Hosts</label>
                <HeldEntry
                  id="resource-hosts-{i}"
                  placeholder="api.example.com"
                  value={editor.getResourceList(i, "hosts")}
                  onvalue={(value) => editor.setResourceList(i, "hosts", value)}
                />
              </div>
              <div class="min-w-0">
                <label class="stamp block" for="resource-paths-{i}">Paths</label>
                <HeldEntry
                  id="resource-paths-{i}"
                  placeholder="/api/**"
                  value={editor.getResourceList(i, "paths")}
                  onvalue={(value) => editor.setResourceList(i, "paths", value)}
                />
              </div>
              <div class="min-w-0">
                <label class="stamp block" for="resource-methods-{i}">Methods</label>
                <HeldEntry
                  id="resource-methods-{i}"
                  placeholder="GET, POST"
                  value={editor.getResourceList(i, "methods")}
                  onvalue={(value) => editor.setResourceList(i, "methods", value)}
                />
              </div>
            </div>

            <div class="border-t border-rule bg-raised/35 px-4 py-4">
              <div class="flex flex-wrap items-start justify-between gap-3">
                <div>
                  <p class="stamp stamp-ink">Excluded resources</p>
                  <p class="mt-1 max-w-[68ch] text-[12px] leading-[1.5] text-muted">
                    Matching exclusions veto this resource. Use <span class="serial">/**</span> and
                    <span class="serial">*</span> to exclude every path and method for a host.
                  </p>
                </div>
                <button type="button" class="act" onclick={() => editor.addExcludedResource(i)}>
                  Add exclusion
                </button>
              </div>
              {#if exclusions.length === 0}
                <p class="mt-4 border border-dashed border-rule px-4 py-5 text-center text-[12px] text-muted">
                  No exclusions. Every request matching the resource above is allowed by this permission.
                </p>
              {:else}
                <ul class="mt-4 border border-rule bg-sheet">
                  {#each exclusions as _, j (j)}
                    <li class="border-b border-rule last:border-b-0">
                      <div class="flex items-center justify-between gap-4 border-b border-rule px-3 py-2">
                        <span class="stamp">Exclusion {String(j + 1).padStart(2, "0")}</span>
                        <button
                          type="button"
                          class="act act-quiet text-seal hover:bg-seal/10 hover:text-seal"
                          onclick={() => editor.removeExcludedResource(i, j)}
                        >
                          Remove
                        </button>
                      </div>
                      <div class="grid gap-5 px-3 py-4 sm:grid-cols-3">
                        <div class="min-w-0">
                          <label class="stamp block" for="resource-{i}-excluded-{j}-hosts">Hosts</label>
                          <HeldEntry
                            id="resource-{i}-excluded-{j}-hosts"
                            placeholder="internal.example.com"
                            value={editor.getExcludedResourceList(i, j, "hosts")}
                            onvalue={(value) => editor.setExcludedResourceList(i, j, "hosts", value)}
                          />
                        </div>
                        <div class="min-w-0">
                          <label class="stamp block" for="resource-{i}-excluded-{j}-paths">Paths</label>
                          <HeldEntry
                            id="resource-{i}-excluded-{j}-paths"
                            placeholder="/**"
                            value={editor.getExcludedResourceList(i, j, "paths")}
                            onvalue={(value) => editor.setExcludedResourceList(i, j, "paths", value)}
                          />
                        </div>
                        <div class="min-w-0">
                          <label class="stamp block" for="resource-{i}-excluded-{j}-methods">Methods</label>
                          <HeldEntry
                            id="resource-{i}-excluded-{j}-methods"
                            placeholder="*"
                            value={editor.getExcludedResourceList(i, j, "methods")}
                            onvalue={(value) => editor.setExcludedResourceList(i, j, "methods", value)}
                          />
                        </div>
                      </div>
                    </li>
                  {/each}
                </ul>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </Section>

  <Section title="Carried data" note="Permission metadata that is passed along with an allowed request.">
    <div class="grid gap-6 sm:grid-cols-2">
      {@render exhibit({
        label: "Data JSON",
        value: editor.getJSON("data"),
        set: (value) => editor.setJSON("data", value),
        lazy: true,
        jsonKey: "data",
        rows: 6,
        placeholder: '{\n  "tenant": "default",\n  "region": "eu"\n}',
        hint: "A JSON object stored as permission.data.",
      })}
      {@render exhibit({
        label: "Scope role map JSON",
        value: editor.getJSON("scope"),
        set: (value) => editor.setJSON("scope", value),
        lazy: true,
        jsonKey: "scope",
        rows: 6,
        placeholder: '{\n  "openid": ["role-id-1", "role-id-2"],\n  "admin": ["admin-role-id"]\n}',
        hint: "Each key is a scope; each value is an array of role IDs.",
      })}
    </div>
  </Section>
{:else if editor.kind === "lmaps"}
  <Section title="Group map" note="Members of this LDAP group receive the mapped roles as sync roles.">
    <div class="grid gap-6 sm:grid-cols-2">
      {#if editor.loadedID}
        <div class="min-w-0">
          <span class="stamp block">LDAP group name</span>
          <p class="serial mt-1.5 text-[13.5px] text-ink">{editor.loadedID}</p>
          <p class="mt-1.5 max-w-[62ch] text-[12px] leading-[1.5] text-muted">
            The map is stored under this name, so it cannot be renamed. Create a new map and revoke
            this one instead.
          </p>
        </div>
      {:else}
        {@render line({
          label: "LDAP group name",
          value: editor.getString("name"),
          set: (value) => editor.setString("name", value),
          placeholder: "ldap-group",
          mono: true,
        })}
      {/if}
      {@render line({
        label: "Role IDs",
        value: editor.getList("role_ids"),
        set: (value) => editor.setList("role_ids", value),
        placeholder: "admin, operator",
        mono: true,
        linksTo: "roles",
      })}
    </div>
  </Section>
{/if}

{#if editor.kind === "users" || editor.kind === "service-accounts"}
  <TemporaryAccessPanel />
{/if}

{#if editor.kind === "users" && editor.loadedID}
  {#key editor.loadedID}
    <PasskeyPanel userID={editor.loadedID} />
    <FederatedIdentityPanel userID={editor.loadedID} />
  {/key}
{/if}
