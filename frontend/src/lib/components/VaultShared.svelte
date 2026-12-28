<script lang="ts">
  import { NO_GROUP, describe, hostStore, type TeamHost } from '../hosts.svelte'
  import { arrivals, teams } from '../teams.svelte'
  import HostBadge from './HostBadge.svelte'
  import Icon from './Icon.svelte'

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
  /** The address, unless it only repeats the name. */
  const address = (h: TeamHost) => (describe(h) === h.name ? '' : describe(h))
</script>

<div {id} class="mt-1.5 basis-full rounded-xl bg-ground p-3.5">
  {#if total}
    <div class="flex flex-wrap items-center gap-3">
      <div role="radiogroup" aria-label="Hosts in {name}" class="flex gap-1 rounded-[11px] border border-line bg-panel p-1">
        {#each [['all', 'All', total], ['mine', 'Shared by you', mine]] as const as [value, text, n] (value)}
          <button
            role="radio"
            aria-checked={only === value}
            class="flex h-7 items-center gap-1.5 rounded-lg px-3 text-xs font-semibold {only === value ? 'bg-accent-chip text-accent-ink' : 'text-muted hover:text-fg'}"
            onclick={() => (only = value)}>{text}<span class="font-medium tabular-nums">{n}</span></button
          >
        {/each}
      </div>
      <button class="ml-auto flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-semibold text-accent-text hover:bg-raised" onclick={() => (arrivals.open = vaultId)}>
        Open in Hosts<Icon name="chevron" size={10} />
      </button>
    </div>
  {/if}
  <div class="flex max-h-[420px] flex-col gap-4 overflow-y-auto {total ? 'mt-3.5' : ''}">
    {#each groups as g (g.name)}
      <section aria-label={g.name}>
        {#if groups.length > 1 || g.name !== NO_GROUP}
          <h5 class="mb-2 flex items-center gap-2 text-xs font-semibold text-muted">{g.name}<span class="font-medium text-subtle tabular-nums">{g.hosts.length}</span></h5>
        {/if}
        <ul class="grid grid-cols-[repeat(auto-fill,minmax(220px,1fr))] gap-2">
          {#each g.hosts as h (h.id)}
            {@const by = isMine(h) ? '' : teams.email(h.addedBy) || 'a former member'}
            <li class="flex min-w-0 items-center gap-3 rounded-xl border border-line bg-panel px-3 py-2.5">
              <HostBadge name={h.name} os={h.os} size={32} />
              <span class="min-w-0 flex-1">
                <span class="block truncate text-[13px] font-semibold" title={h.name}>{h.name}</span>
                {#if address(h)}<span class="block truncate font-mono text-[11px] text-subtle" title={address(h)}>{address(h)}</span>{/if}
                {#if by}<span class="mt-0.5 block truncate text-[11px] text-accent-text" title="Shared by {by}">from {by}</span>{/if}
              </span>
            </li>
          {/each}
        </ul>
      </section>
    {:else}
      <p class="text-xs text-subtle">{only === 'mine' && total ? 'You shared nothing here yet.' : 'No hosts here yet.'} Right-click a host or a group → Share with team.</p>
    {/each}
  </div>
</div>
