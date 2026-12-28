<script lang="ts">
  import { NO_GROUP, describe, hostStore, type TeamHost } from '../hosts.svelte'
  import { teams } from '../teams.svelte'

  // What a team vault holds and who shared it, on the team's card.
  interface Props {
    id: string
    vaultId: string
    name: string
    /** This account. */
    me: string
  }
  let { id, vaultId, name, me }: Props = $props()

  let only = $state<'all' | 'mine'>('all')
  const section = $derived(hostStore.sections.find((s) => s.vault.id === vaultId))
  const total = $derived(section?.hosts.length ?? 0)
  // Empty until the first sync after it was shared here.
  const isMine = (h: TeamHost) => !h.addedBy || h.addedBy === me
  const mine = $derived(section?.hosts.filter(isMine).length ?? 0)
  const groups = $derived(
    (section?.groups ?? [])
      .map((g) => ({ name: g.name, hosts: (g.hosts as TeamHost[]).filter((h) => only === 'all' || isMine(h)) }))
      .filter((g) => g.hosts.length > 0),
  )
</script>

<div {id} class="basis-full pt-1.5 pb-1">
  <div role="radiogroup" aria-label="Hosts in {name}" class="flex gap-1.5">
    {#each [['all', `All ${total}`], ['mine', `Shared by you ${mine}`]] as const as [value, text] (value)}
      <button role="radio" aria-checked={only === value} class="h-7 rounded-full px-3 text-xs font-semibold {only === value ? 'bg-fg text-panel' : 'border border-line text-muted hover:text-fg'}" onclick={() => (only = value)}>{text}</button>
    {/each}
  </div>
  <div class="mt-2 max-h-72 overflow-y-auto">
    {#each groups as g (g.name)}
      {#if groups.length > 1 || g.name !== NO_GROUP}<h5 class="pt-1.5 text-xs font-semibold text-muted">{g.name}</h5>{/if}
      <ul>
        {#each g.hosts as h (h.id)}
          <li class="flex items-baseline gap-3 py-1 text-[13px]">
            <span class="min-w-0 truncate">{h.name}</span>
            <span class="min-w-0 truncate font-mono text-[11px] text-subtle">{describe(h)}</span>
            <span class="ml-auto shrink-0 text-xs text-subtle">{isMine(h) ? 'you' : teams.email(h.addedBy) || 'a former member'}</span>
          </li>
        {/each}
      </ul>
    {:else}
      <p class="py-1 text-xs text-subtle">{only === 'mine' ? 'You shared nothing here yet. Right-click a host or a group → Share.' : 'No hosts here yet.'}</p>
    {/each}
  </div>
</div>
