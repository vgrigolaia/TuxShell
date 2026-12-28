<script lang="ts">
  import { onMount } from 'svelte'
  import { errorMessage } from '../hosts.svelte'
  import { changedHosts, teams, type TargetChange } from '../teams.svelte'
  import Icon from './Icon.svelte'

  // A teammate changed where a host connects. Nothing the user saved for it is used until they answer here; Go holds
  // the connection back, so closing this window is always safe.
  interface Props {
    change: (typeof changedHosts.queue)[number]
  }
  let { change }: Props = $props()

  let dialog: HTMLDialogElement
  let busy = $state(false)
  let error = $state('')
  const id = $props.id()
  const who = $derived(change.changedBy ? teams.email(change.changedBy) : '')

  onMount(() => dialog.showModal())

  async function approve(keep: boolean) {
    busy = true
    error = ''
    try {
      await changedHosts.approve(change, keep)
    } catch (e) {
      const msg = errorMessage(e)
      error = msg.charAt(0).toUpperCase() + msg.slice(1)
    } finally {
      busy = false
    }
  }

  const rows = (c: TargetChange) => [['Before', c.before], ['Now', c.target]] as const
</script>

<dialog
  bind:this={dialog}
  aria-labelledby="{id}-title"
  aria-describedby="{id}-text"
  class="m-auto w-[520px] rounded-2xl border border-line bg-panel p-5 text-fg shadow-2xl backdrop:bg-black/60"
  onclose={() => changedHosts.close(change)}
>
  <h2 id="{id}-title" class="flex items-center gap-2 font-display text-[15px] font-semibold">
    <span class="text-warning"><Icon name="alert" size={17} /></span>{change.name} connects somewhere else now
  </h2>
  <p id="{id}-text" class="mt-2 text-[13px] text-muted">
    {#if who}<span class="font-semibold text-fg">{who}</span> changed this host{:else}Somebody in the team changed this host, or a jump host it goes through{/if}.
    If you didn't expect it, ask them before you connect: your login would go to the new address.
  </p>
  <dl class="mt-3.5 grid grid-cols-[auto_1fr] gap-x-3 gap-y-2 rounded-xl border border-line bg-ground px-3.5 py-3 text-xs">
    {#each rows(change) as [label, value] (label)}
      <dt class="text-subtle">{label}</dt>
      <dd class="font-mono break-all {label === 'Now' ? 'font-semibold text-fg' : 'text-muted'}">{value}</dd>
    {/each}
  </dl>
  <p class="mt-3 text-xs text-subtle">
    “Use my saved login” sends the password, password manager reference or key file you set for this host to the new address too. “Accept without it” removes them from this computer and asks you again.
  </p>
  {#if error}<p role="alert" class="mt-2 text-xs text-warning">{error}</p>{/if}
  <div class="mt-5 flex flex-wrap justify-end gap-2">
    <!-- Cancel comes first and has the focus, so Enter never approves by accident. -->
    <button class="rounded-lg px-3 py-1.5 text-[13px] text-muted hover:bg-raised hover:text-fg" onclick={() => dialog.close()}>Don't connect</button>
    <button class="rounded-lg border border-strong px-3 py-1.5 text-[13px] font-medium hover:bg-raised disabled:opacity-60" disabled={busy} onclick={() => approve(false)}>Accept without it</button>
    <button class="rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-on-accent hover:bg-accent/90 disabled:opacity-60" disabled={busy} onclick={() => approve(true)}>Use my saved login</button>
  </div>
</dialog>
