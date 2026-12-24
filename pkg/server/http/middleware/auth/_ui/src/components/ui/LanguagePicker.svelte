<script lang="ts">
  import { languageName, nativeName } from "../../lib/mails";

  let {
    label,
    value = $bindable(""),
    languages,
    empty,
    hint = "",
    disabled = false,
    native = false,
  }: {
    label: string;
    value?: string;
    languages: string[];
    /** Text of the choice without a language. */
    empty: string;
    hint?: string;
    disabled?: boolean;
    /** Name each language in itself, for a page its speakers read. */
    native?: boolean;
  } = $props();

  const id = $props.id();
  // a stored value the list does not know must stay visible
  const options = $derived(value && !languages.includes(value) ? [...languages, value] : languages);
</script>

<div class="min-w-0">
  <label class="stamp block" for={id}>{label}</label>
  <select {id} {disabled} class="entry mt-1.5" aria-describedby={hint ? `${id}-hint` : undefined} bind:value>
    <option value="">{empty}</option>
    {#each options as code (code)}
      <option value={code} lang={native ? code : undefined}>
        {native ? nativeName(code) : `${languageName(code)} (${code})`}
      </option>
    {/each}
  </select>
  {#if hint}
    <p id="{id}-hint" class="mt-1.5 text-[12px] leading-[1.5] text-muted">{hint}</p>
  {/if}
</div>
