<script lang="ts">
  import { onMount } from 'svelte'
  import * as TeamHostService from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/teamhostservice'
  import type { SharePlan } from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/models'
  import { errorMessage, hostStore, type Host } from '../hosts.svelte'
  import { notices } from '../notices.svelte'
  import { sharing } from '../teams.svelte'
  import Icon from './Icon.svelte'

  // Copies or moves the user's own hosts to a team vault. Says what the team will see and what stays here first.
  interface Props {
    hosts: Host[]
    move: boolean
  }
  let { hosts, move }: Props = $props()

  let dialog: HTMLDialogElement
  let vaultId = $state(hostStore.writable[0]?.id ?? '')
  let plan = $state<SharePlan | null>(null)
  let jumps = $state(true)
  let users = $state(true)
  let busy = $state(false)
  let error = $state('')
  const id = $props.id()

  onMount(() => dialog.showModal())

  $effect(() => {
    const vault = vaultId
    plan = null
    error = ''
    if (!vault) return
    TeamHostService.SharePlan(vault, hosts.map((h) => h.id)).then(
      (p) => vault === vaultId && (plan = p),
      (e) => vault === vaultId && (error = errorMessage(e)),
    )
  })

  const items = $derived(plan?.hosts ?? [])
  const jumpList = $derived(plan?.jumps ?? [])
  const names = (list: string[]) => (list.length < 2 ? (list[0] ?? '') : `${list.slice(0, -1).join(', ')} and ${list[list.length - 1]}`)
  const problems = $derived([...items, ...(jumps ? jumpList : [])].filter((h) => h.problem))
  const others = $derived([...new Set(items.map((h) => h.otherJump).filter(Boolean))])
  const keeps = $derived([...new Set([...items, ...(jumps ? jumpList : [])].flatMap((h) => h.keeps ?? []))])
  const logins = $derived([...new Set([...items, ...(jumps ? jumpList : [])].map((h) => h.user).filter(Boolean))])
  const blocked = $derived(move && (plan?.neededBy ?? []).length > 0)
  const title = $derived(`${move ? 'Move' : 'Copy'} ${hosts.length === 1 ? hosts[0].name : `${hosts.length} hosts`} to a vault`)

  async function share() {
    busy = true
    error = ''
    try {
      const vault = hostStore.vault(vaultId)?.name ?? 'the vault'
      await sharing.share(vaultId, hosts.map((h) => h.id), move, jumps && jumpList.length > 0, users)
      notices.show(`${move ? 'Moved' : 'Copied'} ${hosts.length === 1 ? hosts[0].name : `${hosts.length} hosts`} to ${vault}.`, 5000)
      dialog.close()
    } catch (e) {
      error = errorMessage(e)
    } finally {
      busy = false
    }
  }
</script>

<dialog
  bind:this={dialog}
  aria-labelledby="{id}-title"
  class="m-auto max-h-[85vh] w-[520px] overflow-y-auto rounded-2xl border border-line bg-panel p-5 text-fg shadow-2xl backdrop:bg-black/60"
  onclose={() => (sharing.open = null)}
>
  <h2 id="{id}-title" class="font-display text-[15px] font-semibold">{title}</h2>
  <label class="mt-4 block text-xs font-semibold text-text"
    >Vault
    <select class="mt-1.5 h-10 w-full rounded-[11px] border border-strong bg-field px-3 text-[13.5px] font-normal text-fg focus:border-accent focus:outline-none" bind:value={vaultId}>
      {#each hostStore.writable as v (v.id)}<option value={v.id}>{v.name} · {v.teamName}</option>{/each}
    </select>
  </label>

  {#if plan}
    <section class="mt-4 rounded-xl border border-line bg-ground px-3.5 py-3 text-[13px]" aria-labelledby="{id}-shared">
      <h3 id="{id}-shared" class="flex items-center gap-2 font-semibold"><span class="text-accent-text"><Icon name="users" size={15} /></span>Everyone in the vault will see</h3>
      <p class="mt-1.5 text-xs leading-relaxed text-muted">Name, group, tags, address, port, jump host{logins.length && users ? ' and login name' : ''}.</p>
      <ul class="mt-2 flex max-h-36 flex-col gap-1 overflow-y-auto">
        {#each items as h (h.id)}
          <li class="flex items-baseline gap-2">
            <span class="truncate">{h.name}</span><span class="truncate font-mono text-[11px] text-subtle">{users && h.user ? `${h.user}@` : ''}{h.target}</span>
          </li>
        {/each}
      </ul>
      {#if logins.length}
        <label class="mt-2.5 flex items-start gap-2 text-xs">
          <input type="checkbox" class="mt-0.5 accent-accent" bind:checked={users} />
          <span>Share the login {logins.length === 1 ? 'name' : 'names'} <span class="font-mono">{names(logins)}</span> too<span class="block text-subtle">Turn it off for a personal login: only you keep it.</span></span>
        </label>
      {/if}
    </section>

    <section class="mt-3 rounded-xl border border-line bg-ground px-3.5 py-3 text-[13px]" aria-labelledby="{id}-own">
      <h3 id="{id}-own" class="flex items-center gap-2 font-semibold"><span class="text-success"><Icon name="lock" size={15} /></span>Stays on this computer</h3>
      <p class="mt-1.5 text-xs leading-relaxed text-muted">
        {#if keeps.length}Your {names(keeps)}. {keeps.length === 1 ? 'It keeps' : 'They keep'} working for you here; teammates set their own.
        {:else}Passwords, keys and password manager references are never shared. These hosts have none set.{/if}
      </p>
    </section>

    {#if jumpList.length}
      <label class="mt-3 flex items-start gap-2 text-[13px]">
        <input type="checkbox" class="mt-0.5 accent-accent" bind:checked={jumps} />
        <span>
          Also copy the jump {jumpList.length === 1 ? 'host' : 'hosts'} {names(jumpList.map((j) => j.name))}
          <span class="block text-xs text-subtle">Teammates can't get through without {jumpList.length === 1 ? 'it' : 'them'}. Yours {jumpList.length === 1 ? 'stays' : 'stay'} in My hosts as well.</span>
        </span>
      </label>
    {/if}
    {#if others.length}
      <p class="mt-3 rounded-xl border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
        The vault has its own {names(others)} with another address. The shared {hosts.length === 1 ? 'host' : 'hosts'} will connect through that one.
      </p>
    {/if}
    {#if move && plan.tunnels?.length}
      <p class="mt-3 text-xs text-muted">
        {plan.tunnels.length === 1 ? 'The tunnel' : 'The tunnels'} {names(plan.tunnels)} {plan.tunnels.length === 1 ? 'goes' : 'go'} through {hosts.length === 1 ? 'it' : 'them'} and will move too, so the team will see {plan.tunnels.length === 1 ? 'it' : 'them'}.
      </p>
    {/if}
    {#if blocked}
      <p role="alert" class="mt-3 rounded-xl border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
        {names(plan.neededBy ?? [])} in My hosts {plan.neededBy?.length === 1 ? 'connects' : 'connect'} through {hosts.length === 1 ? 'this host' : 'one of these'} and would stop working. Copy instead, or move {plan.neededBy?.length === 1 ? 'it' : 'them'} along.
      </p>
    {/if}
    {#each problems as h (h.id)}
      <p role="alert" class="mt-3 rounded-xl border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">{h.name}: {h.problem}.</p>
    {/each}
  {/if}
  {#if error}<p role="alert" class="mt-3 text-xs text-warning">{error}</p>{/if}

  <div class="mt-5 flex justify-end gap-2">
    <button class="rounded-lg px-3 py-1.5 text-[13px] text-muted hover:bg-raised hover:text-fg" onclick={() => dialog.close()}>Cancel</button>
    <button
      class="rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-on-accent hover:bg-accent/90 disabled:opacity-50"
      disabled={busy || !plan || blocked || problems.length > 0}
      onclick={share}>{busy ? 'Working…' : move ? 'Move and share' : 'Copy and share'}</button
    >
  </div>
</dialog>
