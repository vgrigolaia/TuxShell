<script lang="ts">
  import { onMount } from 'svelte'

  interface Props {
    title: string
    label: string
    initial: string
    hint?: string
    /** Where it can be saved; the choice shows when there is more than one place. */
    places?: { id: string; name: string; hint: string }[]
    place?: string
    submitLabel: string
    onSubmit: (value: string, place: string) => void
    onClose: () => void
  }
  let { title, label, initial, hint, places = [], place = '', submitLabel, onSubmit, onClose }: Props = $props()

  let dialog: HTMLDialogElement
  let input: HTMLInputElement
  // svelte-ignore state_referenced_locally
  let value = $state(initial)
  // svelte-ignore state_referenced_locally
  let where = $state(place)
  const help = $derived(places.length > 1 ? places.find((p) => p.id === where)?.hint : hint)
  const id = $props.id()

  onMount(() => {
    dialog.showModal()
    input.select()
  })
</script>

<dialog
  bind:this={dialog}
  aria-labelledby="{id}-title"
  class="m-auto w-[400px] rounded-2xl border border-line bg-panel p-5 text-fg shadow-2xl backdrop:bg-black/60"
  onclose={onClose}
>
  <form
    onsubmit={(e) => {
      e.preventDefault()
      onSubmit(value, where)
      dialog.close()
    }}
  >
    <h2 id="{id}-title" class="font-display text-[15px] font-semibold">{title}</h2>
    <label class="mt-4 mb-1 block text-xs text-muted" for="{id}-input">{label}</label>
    <input
      bind:this={input}
      bind:value
      id="{id}-input"
      class="w-full rounded-lg border border-line bg-ground px-3 py-2 text-[13px] text-fg focus:border-accent focus:outline-none"
      autocomplete="off"
      spellcheck="false"
      aria-describedby={help ? `${id}-hint` : undefined}
    />
    {#if places.length > 1}
      <label class="mt-3 mb-1 block text-xs text-muted" for="{id}-place">Save in</label>
      <select id="{id}-place" class="h-9 w-full rounded-lg border border-line bg-ground px-3 text-[13px] text-fg focus:border-accent focus:outline-none" bind:value={where}>
        {#each places as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
      </select>
    {/if}
    {#if help}<p id="{id}-hint" class="mt-1.5 text-xs text-subtle">{help}</p>{/if}
    <div class="mt-5 flex justify-end gap-2">
      <button type="button" class="rounded-lg px-3 py-1.5 text-[13px] text-muted hover:bg-raised hover:text-fg" onclick={() => dialog.close()}>Cancel</button>
      <button type="submit" class="rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-on-accent hover:bg-accent/90">{submitLabel}</button>
    </div>
  </form>
</dialog>
