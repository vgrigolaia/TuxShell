<script lang="ts">
  import { NO_GROUP, asTeam, describe, hostStore, type Host, type VaultSection } from '../hosts.svelte'
  import { hostStatus } from '../status.svelte'
  import { keys } from '../platform'
  import { arrivals } from '../teams.svelte'
  import HostBadge from './HostBadge.svelte'
  import Icon from './Icon.svelte'
  import StatusDot from './StatusDot.svelte'

  // One team vault in the hosts panel. Its order is the same for everyone, so nothing is dragged here.
  interface Props {
    section: VaultSection
    /** Shows everything open, while filtering. */
    expanded: boolean
    collapsed: boolean
    picked: ReadonlySet<number>
    selectedId: number | null
    onToggle: () => void
    onNew: (group?: string) => void
    onRowClick: (e: MouseEvent, host: Host) => void
    onMenu: (e: MouseEvent | KeyboardEvent, host: Host) => void
    onEdit: (host: Host) => void
  }
  let { section, expanded, collapsed, picked, selectedId, onToggle, onNew, onRowClick, onMenu, onEdit }: Props = $props()

  const vault = $derived(section.vault)
  const open = $derived(expanded || !collapsed)
</script>

<section aria-labelledby="vault-head-{vault.id}" class="flex flex-col gap-1 border-t border-line pt-3">
  <h3 class="flex items-center gap-1">
    <button
      id="vault-head-{vault.id}"
      class="flex min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-1 text-left hover:bg-raised"
      aria-expanded={open}
      title="{vault.name} · {vault.teamName}{vault.readOnly ? ' · you can connect, not change' : ''}"
      onclick={onToggle}
    >
      <span class="shrink-0 text-accent-text"><Icon name="users" size={13} /></span>
      <span class="truncate text-[13px] font-semibold">{vault.name}</span>
      <span class="min-w-0 flex-1 truncate text-[11px] text-subtle">{vault.teamName}</span>
      {#if arrivals.count(vault.id)}<span class="shrink-0 rounded-full bg-accent px-1.5 text-[10.5px] font-bold text-on-accent">{arrivals.count(vault.id)} new</span>{/if}
      {#if vault.readOnly}<span class="shrink-0 text-subtle" role="img" aria-label="Read only"><Icon name="lock" size={12} /></span>{/if}
      <span class="shrink-0 text-subtle transition-transform {open ? 'rotate-90' : ''}"><Icon name="chevron" size={11} /></span>
    </button>
    {#if !vault.readOnly}
      <button class="grid size-6 shrink-0 place-items-center rounded-md text-subtle hover:bg-raised hover:text-fg" aria-label="New host in {vault.name}" title="New host in {vault.name}" onclick={() => onNew()}>
        <Icon name="plus" size={13} />
      </button>
    {/if}
  </h3>
  {#if open}
    {#if !section.hosts.length}
      <p class="px-2 py-1.5 text-xs text-subtle">{vault.readOnly ? 'No hosts in this vault yet.' : 'No hosts yet. Add one with +, or right-click one of your hosts or groups → Share.'}</p>
    {/if}
    {#each section.groups as group (group.name)}
      <div class="flex flex-col gap-0.5">
        {#if section.groups.length > 1 || group.name !== NO_GROUP}
          <div class="group/g flex items-center">
            <h4 class="cap min-w-0 flex-1 truncate px-2 pt-1 pb-1">{group.name}</h4>
            {#if !vault.readOnly && group.name !== NO_GROUP}
              <button class="grid size-5 shrink-0 place-items-center rounded-md text-subtle opacity-0 group-hover/g:opacity-100 hover:bg-raised hover:text-fg focus-visible:opacity-100" aria-label="New host in {group.name}" title="New host in {group.name}" onclick={() => onNew(group.name)}><Icon name="plus" size={12} /></button>
            {/if}
          </div>
        {/if}
        <ul class="flex flex-col gap-0.5">
          {#each group.hosts as host (host.id)}
            {@const chosen = picked.has(host.id)}
            {@const changed = asTeam(host)?.changed}
            <li class="group relative rounded-[10px]">
              <button
                id="host-row-{host.id}"
                class="flex w-full items-center gap-2.5 rounded-[10px] px-2 py-1.5 text-left text-[13px] transition-colors hover:bg-raised {chosen || host.id === selectedId ? 'bg-select text-fg' : 'text-text'}"
                title={changed
                  ? 'A teammate changed where this host connects; you’ll be asked before it is used'
                  : `Connect to ${describe(host)}${hostStatus.label(host.id) ? ` · ${hostStatus.label(host.id)}` : ''} · ${keys('Ctrl+click')} to pick for tiles`}
                aria-haspopup="menu"
                aria-pressed={chosen || undefined}
                onclick={(e) => onRowClick(e, host)}
                oncontextmenu={(e) => onMenu(e, host)}
                onkeydown={(e) => (e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey)) && onMenu(e, host)}
              >
                <HostBadge name={host.name} os={host.os} />
                <span class="min-w-0 flex-1 truncate">{host.name}</span>
                {#if arrivals.marked(host)}<span class="shrink-0 rounded-full bg-accent-chip px-1.5 text-[10.5px] font-semibold text-accent-ink">New</span>{/if}
                <span class="flex group-focus-within:opacity-0 group-hover:opacity-0">
                  {#if changed}<span class="text-warning" role="img" aria-label="Changed by a teammate"><Icon name="alert" size={13} /></span>
                  {:else}<StatusDot state={hostStatus.state(host.id)} label={hostStatus.label(host.id)} />{/if}
                </span>
              </button>
              <button
                class="absolute top-1/2 right-1.5 grid size-6 -translate-y-1/2 place-items-center rounded-md text-subtle opacity-0 group-hover:opacity-100 hover:bg-line hover:text-fg focus-visible:opacity-100"
                aria-label={hostStore.canEdit(host) ? `Edit ${host.name}` : `My settings for ${host.name}`}
                onclick={() => onEdit(host)}
              >
                <Icon name={hostStore.canEdit(host) ? 'edit' : 'gear'} size={13} />
              </button>
            </li>
          {/each}
        </ul>
      </div>
    {/each}
  {/if}
</section>
