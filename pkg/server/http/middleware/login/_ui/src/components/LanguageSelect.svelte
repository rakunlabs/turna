<script lang="ts">
  export let languages: { code: string; name: string }[];
  export let value: string;
  export let label: string;
  export let className = "";
  export let onChange: (code: string) => void;
</script>

<!-- a native select behind an icon: the list is the one of the platform -->
<div
  class={`login-language absolute top-4 flex h-8 w-8 items-center justify-center rounded-md text-muted transition focus-within:ring-2 focus-within:ring-brand/40 hover:bg-hover hover:text-ink sm:top-5 ${className}`}
>
  <!-- lucide globe -->
  <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <circle cx="12" cy="12" r="10"></circle>
    <path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"></path>
    <path d="M2 12h20"></path>
  </svg>
  <select
    {value}
    aria-label={label}
    title={languages.find(({ code }) => code === value)?.name}
    on:change={(e) => onChange(e.currentTarget.value)}
    class="absolute inset-0 h-full w-full cursor-pointer appearance-none bg-surface text-sm text-ink opacity-0"
  >
    {#each languages as { code, name }}
      <option value={code} lang={code}>{name}</option>
    {/each}
  </select>
</div>
