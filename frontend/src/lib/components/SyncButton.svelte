<script lang="ts">
  import { cloudSync, syncedAgo } from '../cloudsync.svelte'
  import Icon from './Icon.svelte'

  // Title-bar cloud: the sync state at a glance, with a small popover.
  interface Props {
    /** Opens Home → Sync & Teams. */
    onOpen: () => void
  }
  let { onOpen }: Props = $props()

  let open = $state(false)
  let box = $state<HTMLDivElement>()
  const wc = 'grid size-[30px] place-items-center rounded-[9px] text-muted hover:bg-raised hover:text-fg'

  const st = $derived(cloudSync.status)
  const label = $derived(
    {
      off: 'Sync is off',
      syncing: 'Syncing…',
      problem: `Sync problem: ${st.lastError}`,
      kit: 'Synced. Save your Emergency Kit',
      ok: `Synced ${syncedAgo(st.lastSync)}`,
    }[cloudSync.state],
  )

  $effect(() => {
    if (!open) return
    const away = (e: MouseEvent) => box && !box.contains(e.target as Node) && (open = false)
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && (open = false)
    setTimeout(() => window.addEventListener('mousedown', away))
    window.addEventListener('keydown', esc)
    return () => {
      window.removeEventListener('mousedown', away)
      window.removeEventListener('keydown', esc)
    }
  })

  function go() {
    open = false
    onOpen()
  }
</script>

<div class="relative" bind:this={box}>
  <button
    class="relative {wc} {open ? 'bg-accent-chip text-accent-ink' : ''}"
    aria-label={label}
    title={label}
    aria-expanded={open}
    aria-haspopup="dialog"
    onclick={() => (cloudSync.state === 'off' ? onOpen() : (open = !open))}
  >
    <span class:animate-pulse={cloudSync.state === 'syncing'}>
      <Icon name={cloudSync.state === 'off' ? 'cloudOff' : cloudSync.state === 'problem' ? 'cloudOff' : 'cloudCheck'} size={15} />
    </span>
    {#if cloudSync.state === 'problem' || cloudSync.state === 'kit'}
      <span class="absolute top-1 right-1 size-1.5 rounded-full bg-warning" aria-hidden="true"></span>
    {:else if cloudSync.state === 'ok'}
      <span class="absolute top-1 right-1 size-1.5 rounded-full bg-success" aria-hidden="true"></span>
    {/if}
  </button>

  {#if open}
    <div role="dialog" aria-label="Sync" class="absolute top-full right-0 z-50 mt-2 w-[300px] rounded-2xl border border-line bg-panel p-4 text-fg shadow-2xl">
      <div class="flex items-center gap-2.5">
        <span class={cloudSync.state === 'problem' || cloudSync.state === 'kit' ? 'text-warning' : 'text-success'}>
          <Icon name={cloudSync.state === 'problem' ? 'cloudOff' : 'cloudCheck'} size={18} />
        </span>
        <p class="min-w-0 flex-1 text-[13px] font-semibold" role="status">
          {cloudSync.state === 'problem' ? st.lastError : cloudSync.state === 'syncing' ? 'Syncing…' : `Synced ${syncedAgo(st.lastSync)}`}
        </p>
      </div>
      <p class="mt-1 truncate text-xs text-subtle">{st.email}</p>
      {#if st.kitPending}<p class="mt-2 text-xs text-warning">Your Emergency Kit isn't saved yet.</p>{/if}
      <div class="mt-3 flex gap-2">
        <button
          class="h-8 flex-1 rounded-[9px] bg-accent text-[12.5px] font-semibold text-on-accent hover:bg-accent/90 disabled:opacity-50"
          disabled={cloudSync.busy || st.syncing}
          onclick={() => void cloudSync.syncNow()}>Sync now</button
        >
        <button class="h-8 flex-1 rounded-[9px] border border-line text-[12.5px] text-muted hover:bg-raised hover:text-fg" onclick={go}>Sync & Teams</button>
      </div>
    </div>
  {/if}
</div>
