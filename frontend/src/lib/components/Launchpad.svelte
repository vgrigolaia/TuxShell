<script lang="ts" module>
  // Scanning ~/.ssh/config starts an `ssh -G` per alias, so the result is
  // reused until the saved hosts change.
  let scanned: { key: string; aliases: Promise<string[]> } | undefined
</script>

<script lang="ts">
  import type { Snippet } from 'svelte'
  import { onMount } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { MAX_PANES } from '../layout'
  import * as SshConfig from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/sshconfig/service'
  import { JUMP_GROUP, NO_GROUP, asTeam, describe, hostStore, type Host, type HostGroup } from '../hosts.svelte'
  import { arrivals, sharing } from '../teams.svelte'
  import { hostStatus } from '../status.svelte'
  import { best } from '../fuzzy'
  import HostBadge from './HostBadge.svelte'
  import StatusDot from './StatusDot.svelte'
  import Icon from './Icon.svelte'
  import { notices } from '../notices.svelte'
  import PromptDialog from './PromptDialog.svelte'
  import KeyGenerator from './KeyGenerator.svelte'
  import KeyToServer from './KeyToServer.svelte'
  import type { Key } from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/keygen/models'
  import ContextMenu, { type MenuItem } from './ContextMenu.svelte'
  import SnippetsPage from './SnippetsPage.svelte'
  import TunnelsPage from './TunnelsPage.svelte'
  import HistoryPage from './HistoryPage.svelte'
  import LayoutsPage from './LayoutsPage.svelte'
  import SyncPage from './SyncPage.svelte'
  import { cloudSync } from '../cloudsync.svelte'
  import { layouts } from '../layouts.svelte'
  import { snippets } from '../snippets.svelte'
  import { tunnels } from '../tunnels.svelte'
  import { onePassword } from '../onepassword.svelte'
  import { prefs } from '../settings.svelte'
  import { isWindows } from '../platform'
  import { keybindings } from '../keybindings.svelte'

  interface Props {
    /** The host open in the editor. */
    selectedId: number | null
    onEdit: (host: Host) => void
    onConnect: (host: Host) => void
    onConnectAs: (host: Host) => void
    onDuplicate: (host: Host) => void
    onDelete: (host: Host) => void
    onConnectTarget: (target: string) => void
    /** A group name preselects it in the new host; a vault id makes it a team host. */
    onNew: (group?: string, vaultId?: string) => void
    /** Opens the import window, at the ~/.ssh/config list when asked. */
    onImport: (start?: 'sshconfig') => void
    /** The host editor, shown on the right when a host is selected. */
    editor?: Snippet
    /** The open tabs, under the sections (Preferences → Open tabs). */
    openTabs?: Snippet
    /** Double-clicking Hosts opens the terminal view with the host list. */
    onOpenHostList: () => void
    /** Opens Preferences. */
    onPreferences: () => void
    /** Saves all open tabs as a layout; missing when none is open. */
    onSaveTabs?: () => void
    /** Opens several hosts as panes of one new tab. */
    onOpenSplit: (hosts: Host[]) => void
    /** Opens several hosts, each in its own tab. */
    onOpenTabs: (hosts: Host[]) => void
    /** Which Home section shows. */
    page?: 'hosts' | 'layouts' | 'snippets' | 'tunnels' | 'history' | 'sync'
  }
  let { selectedId, onEdit, onConnect, onConnectAs, onDuplicate, onDelete, onConnectTarget, onNew, onImport, onOpenHostList, onPreferences, onSaveTabs, onOpenSplit, onOpenTabs, editor, openTabs, page = $bindable('hosts') }: Props = $props()

  let query = $state('')
  // A click marks a card (click more to open several together; Shift+click
  // marks a range); double-click or Enter connects, right-click has the rest.
  let marked = $state<number | null>(null)
  const picks = new SvelteSet<number>()

  function onCardClick(e: MouseEvent, h: Host) {
    // The second click of a double-click connects (ondblclick), so it doesn't unmark.
    if (swallowClick || e.detail > 1) return
    const ids = cards.map((c) => c.id)
    if (e.shiftKey && marked !== null && ids.includes(marked)) {
      const [a, b] = [ids.indexOf(marked), ids.indexOf(h.id)].sort((x, y) => x - y)
      for (const id of ids.slice(a, b + 1)) picks.add(id)
    } else if (picks.has(h.id)) picks.delete(h.id)
    else picks.add(h.id)
    marked = h.id
  }

  const pickedHosts = $derived(hostStore.all.filter((h) => picks.has(h.id)))
  const ownPicked = $derived(pickedHosts.filter((h) => !asTeam(h)))

  function openPicked(how: 'split' | 'tabs') {
    const hosts = pickedHosts
    picks.clear()
    if (how === 'split') onOpenSplit(hosts.slice(0, MAX_PANES))
    else onOpenTabs(hosts)
  }

  function connectOne(h: Host) {
    picks.clear()
    onConnect(h)
  }
  let menu = $state<{ x: number; y: number; host: Host } | null>(null)

  function openMenu(e: MouseEvent | KeyboardEvent, host: Host) {
    e.preventDefault()
    marked = host.id
    if (e instanceof MouseEvent && e.type === 'contextmenu') {
      menu = { x: e.clientX, y: e.clientY, host }
    } else {
      const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
      menu = { x: r.left + 24, y: r.top + 48, host }
    }
  }

  function onCardKey(e: KeyboardEvent, host: Host) {
    if (e.key === 'Enter') {
      e.preventDefault()
      connectOne(host)
    } else if (e.key === 'ContextMenu' || (e.key === 'F10' && e.shiftKey)) openMenu(e, host)
  }

  const menuItems = (host: Host): MenuItem[] => {
    const connect = [
      { label: 'Connect', run: () => onConnect(host) },
      ...(host.protocol === 'serial' ? [] : [{ label: 'Connect as…', run: () => onConnectAs(host) }]),
    ]
    if (!hostStore.canEdit(host)) return [...connect, { label: 'My settings…', run: () => onEdit(host) }]
    const team = !!asTeam(host)
    return [
      ...connect,
      { label: 'Edit…', run: () => onEdit(host) },
      { label: 'Duplicate…', run: () => onDuplicate(host) },
      ...(!team && host.protocol !== 'serial' && hostStore.writable.length
        ? [
            { label: 'Share with team…', separator: true, run: () => sharing.start([host], false) },
            { label: 'Move to team…', run: () => sharing.start([host], true) },
          ]
        : []),
      { label: team ? 'Delete for the team…' : 'Delete…', separator: hostStore.writable.length > 0, run: () => onDelete(host), danger: true },
    ]
  }
  let group = $state<string | null>(null)
  // The "Favourites" chip: hosts of every starred group. Home opens on it while any group is starred.
  const FAVORITES = '\u0000favorites'
  // The chip of a team vault is VAULT + its id.
  const VAULT = '\u0000vault:'
  const section = $derived(group?.startsWith(VAULT) ? hostStore.sections.find((s) => VAULT + s.vault.id === group) : undefined)
  let picked = false
  function pick(name: string | null) {
    picked = true
    group = name
  }
  $effect(() => {
    const any = hostStore.favorites.size > 0
    if (any && !picked) group = FAVORITES
    else if (!any && group === FAVORITES) group = null
    // Left the team, or lost access to the vault.
    if (group?.startsWith(VAULT) && hostStore.loaded && !section) group = null
  })
  $effect(() => {
    if (!arrivals.open) return
    const id = arrivals.open
    arrivals.open = ''
    query = ''
    page = 'hosts'
    if (hostStore.vault(id)) pick(VAULT + id)
  })
  // Looking at a vault is seeing its new hosts; they stay marked meanwhile.
  $effect(() => {
    if (section && page === 'hosts' && !query && document.hasFocus()) void arrivals.seen(section.vault.id)
  })
  const groupHint = "Then add hosts to it, or pick it in a host's Group field."
  // In a vault the cards stand under their groups. Each heading is before the first card of its group.
  const headings = $derived.by(() => {
    const out = new Map<number, HostGroup>()
    if (!section || query.trim() || (section.groups.length === 1 && section.groups[0].name === NO_GROUP)) return out
    for (const g of section.groups) out.set(g.hosts[0].id, g)
    return out
  })
  // Right-click on a group chip: add a host to it, or a new group.
  let chipMenu = $state<{ x: number; y: number; name: string } | null>(null)
  let newGroup = $state(false)
  let newKey = $state(false)
  let keyForServer = $state<Key | null>(null)
  let renaming = $state<string | null>(null)
  function openChipMenu(e: MouseEvent, name: string) {
    e.preventDefault()
    chipMenu = { x: e.clientX, y: e.clientY, name }
  }
  const groupHosts = (name: string) => hostStore.groups.find((g) => g.name === name)?.hosts ?? []
  const chipMenuItems = (name: string): MenuItem[] => [
    ...(name === JUMP_GROUP ? [] : [{ label: 'Add host here', run: () => onNew(name === NO_GROUP ? undefined : name) }]),
    { label: 'New group…', run: () => (newGroup = true) },
    ...(hostStore.writable.length && groupHosts(name).length ? [{ label: 'Share group with team…', icon: 'users' as const, run: () => sharing.start(groupHosts(name), false, { group: name }) }] : []),
    ...(name === NO_GROUP || name === JUMP_GROUP ? [] : [{ label: 'Rename group…', separator: true, run: () => (renaming = name) }]),
    { label: hostStore.favorites.has(name) ? 'Remove from favourites' : 'Add to favourites', icon: 'star', separator: name === NO_GROUP || name === JUMP_GROUP, run: () => hostStore.toggleFavorite(name) },
  ]
  // Unsaved ~/.ssh/config aliases; the banner leaves out the ones hidden with its ×.
  let unsaved = $state<string[]>([])
  const hidden = $derived(new Set(prefs.value.hiddenSshConfigHosts ?? []))
  const found = $derived(unsaved.filter((a) => !hidden.has(a)).length)
  let search = $state<HTMLInputElement>()

  // Rescan when hosts are saved, imported or deleted, so the banner stays true.
  $effect(() => {
    if (!hostStore.loaded) return
    const key = hostStore.list.map((h) => h.alias).join('\n')
    if (scanned?.key !== key)
      scanned = {
        key,
        aliases: SshConfig.Scan().then(
          (list) => (list ?? []).filter((c) => !c.imported && !c.error).map((c) => c.alias),
          () => [],
        ),
      }
    const current = scanned
    void current.aliases.then((a) => scanned === current && (unsaved = a))
  })

  const hour = new Date().getHours()
  const greeting = hour < 5 ? 'Good evening' : hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening'

  // Empty groups are listed too, so a new group can be seen and dragged into.
  // Starred groups come first (hostStore.groups sorts them).
  const groups = $derived(hostStore.groups)

  // Drag a card onto a group chip to move that host. Pointer events, because HTML5 drag is unreliable in WebKitGTK.
  let drag = $state<{ host: Host; x: number; y: number; moved: boolean; over: string | null } | null>(null)
  let swallowClick = false
  const droppable = (name: string | undefined) => !!name && name !== JUMP_GROUP
  function startDrag(e: PointerEvent, host: Host) {
    // Team hosts aren't moved between the user's own groups.
    if (e.button !== 0 || asTeam(host)) return
    const sx = e.clientX
    const sy = e.clientY
    drag = { host, x: sx, y: sy, moved: false, over: null }
    const state = drag
    const move = (ev: PointerEvent) => {
      if (!state.moved && Math.hypot(ev.clientX - sx, ev.clientY - sy) < 6) return
      state.moved = true
      state.x = ev.clientX
      state.y = ev.clientY
      const name = document.elementFromPoint(ev.clientX, ev.clientY)?.closest<HTMLElement>('[data-chip]')?.dataset.chip
      state.over = droppable(name) ? (name ?? null) : null
    }
    const end = (ev: PointerEvent) => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', end)
      window.removeEventListener('pointercancel', end)
      const target = ev.type === 'pointerup' && state.moved ? state.over : null
      if (state.moved) {
        swallowClick = true
        setTimeout(() => (swallowClick = false), 0)
      }
      drag = null
      if (target !== null && target !== (host.group || NO_GROUP)) {
        const label = target === NO_GROUP ? 'Ungrouped' : target
        void hostStore.moveHost(host.id, target === NO_GROUP ? '' : target, 0).then(() => notices.show(`Moved ${host.name} to ${label}.`, 4000))
      }
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', end)
    window.addEventListener('pointercancel', end)
  }

  const cards = $derived.by(() => {
    const q = query.trim()
    const hosts = [...groups.flatMap((g) => g.hosts), ...hostStore.team]
    // Searching from the Favourites view looks through every host.
    const inGroup =
      group === FAVORITES
        ? q
          ? hosts
          : groups.filter((g) => hostStore.favorites.has(g.name)).flatMap((g) => g.hosts)
        : section
          ? section.groups.flatMap((g) => g.hosts)
          : group
            ? (groups.find((g) => g.name === group)?.hosts ?? [])
            : hosts
    if (!q) return inGroup
    return inGroup
      .map((h) => ({ h, s: best(q, [h.name, h.hostname, h.alias, h.group, describe(h), ...(h.tags ?? [])]) }))
      .filter((r) => r.s > 0)
      .sort((a, b) => b.s - a.s)
      .map((r) => r.h)
  })

  // Loose check for "[user@]host[:port]"; Go does the real validation.
  const looksLikeTarget = (q: string) => /^[^\s-][^\s]*$/.test(q) && /[@.:]/.test(q)

  onMount(() => {
    search?.focus()
    void snippets.load()
  })

  function submit() {
    const q = query.trim()
    if (cards.length && q) onConnect(cards[0])
    else if (q && looksLikeTarget(q)) onConnectTarget(q)
  }

  const refHosts = $derived(hostStore.all.filter((h) => h.passwordRef).length)
  onMount(() => void onePassword.refresh())

  function auth(h: Host) {
    if (asTeam(h)?.changed) return 'changed by a teammate'
    if (h.proxyJump) return `via ${h.proxyJump}`
    if (h.passwordRef) return h.passwordRef.startsWith('keepassxc:') ? 'KeePassXC ref' : '1Password ref'
    if (h.protocol === 'rdp') return h.passwordSaved ? 'remote desktop · password saved' : 'remote desktop'
    if (h.protocol === 'serial') return 'serial console'
    return h.passwordSaved ? 'password saved' : h.identityFile ? 'key file' : 'default keys'
  }

  const chip = 'flex h-[34px] items-center gap-1.5 rounded-full px-3.5 text-[13px] font-semibold'
</script>

<div class="flex min-h-0 min-w-0 flex-1 gap-2.5">
  <nav aria-label="Home" class="flex w-[232px] shrink-0 flex-col gap-1 rounded-panel border border-line bg-raised px-3.5 py-5">
    {#each [['hosts', 'Hosts', 'server', hostStore.all.length && hostStore.counted], ['layouts', 'Layouts', 'tab', layouts.list.length], ['snippets', 'Snippets', 'code', snippets.all.length], ['tunnels', 'Tunnels', 'tunnel', tunnels.list.length], ['history', 'History', 'clock', 0], ['sync', 'Sync & Teams', 'cloud', 0]] as const as [id, name, icon, count] (id)}
      <button
        class="flex h-10 items-center gap-3 rounded-xl px-3 text-sm font-medium {page === id ? 'bg-panel text-fg shadow-sm' : 'text-text hover:bg-panel/60'}"
        aria-current={page === id ? 'page' : undefined}
        title={id === 'hosts' ? 'Double-click to open the host list with your terminals' : undefined}
        onclick={() => (page = id)}
        ondblclick={() => id === 'hosts' && onOpenHostList()}
      >
        <span class={page === id ? 'text-accent' : ''}><Icon name={icon} size={17} /></span>{name}
        {#if count}<span class="ml-auto text-xs text-subtle">{id === 'tunnels' && tunnels.running ? `${tunnels.running} on` : count}</span>{/if}
        {#if id === 'sync'}
          {#if cloudSync.state === 'off'}<span class="ml-auto rounded-full bg-accent/15 px-2 py-0.5 text-[10.5px] font-semibold text-accent-text">New</span>
          {:else}<span class="ml-auto size-2 rounded-full {cloudSync.state === 'problem' || cloudSync.state === 'kit' ? 'bg-warning' : 'bg-success'}" aria-label={cloudSync.state === 'problem' ? 'sync problem' : 'synced'}></span>{/if}
        {/if}
      </button>
    {/each}
    {#if openTabs}
      <div class="-mx-1 mt-3 flex min-h-0 flex-col border-t border-line px-1 pt-3">{@render openTabs()}</div>
    {/if}

    <div class="mt-auto flex flex-col gap-2 rounded-2xl border border-line bg-panel p-3.5">
      <div class="flex items-center gap-2 text-[13px] font-bold">
        <span class={onePassword.status?.version || refHosts ? 'text-accent-text' : 'text-subtle'}><Icon name="shield" size={14} /></span>1Password · KeePassXC
      </div>
      <p class="text-xs leading-relaxed text-subtle">
        {#if onePassword.status && !onePassword.status.version && !refHosts}
          Sign in with references to 1Password or KeePassXC: see Preferences → Security.
        {:else}
          {refHosts === 0 ? 'No hosts use a password manager reference yet.' : `${refHosts} ${refHosts === 1 ? 'host signs' : 'hosts sign'} in from a password manager.`}
          {#if prefs.value.onePasswordAgent && !isWindows}SSH agent on.{/if}
        {/if}
        TuxShell never stores their passwords.
      </p>
    </div>
  </nav>

  {#if page === 'layouts'}
    <LayoutsPage {onSaveTabs} />
  {:else if page === 'snippets'}
    <SnippetsPage />
  {:else if page === 'tunnels'}
    <TunnelsPage />
  {:else if page === 'history'}
    <HistoryPage {onConnect} {onConnectTarget} {onPreferences} />
  {:else if page === 'sync'}
    <SyncPage />
  {:else}
  <main class="flex min-w-0 flex-1 flex-col gap-5 overflow-y-auto rounded-panel border border-line bg-ground px-7 py-6">
    <header class="flex flex-wrap items-center gap-3.5">
      <h1 class="font-display text-3xl font-bold tracking-[-0.03em]">{greeting}</h1>
      <div class="ml-auto flex gap-2.5">
        <button
          class="flex h-[42px] items-center gap-2 rounded-[13px] border border-strong bg-panel px-4 text-sm font-semibold hover:bg-raised"
          title="Make a key pair to log in to servers without a password"
          onclick={() => (newKey = true)}><Icon name="lock" size={15} />New SSH key</button
        >
        <button class="h-[42px] rounded-[13px] border border-strong bg-panel px-4 text-sm font-semibold hover:bg-raised" onclick={() => onImport()}>Import</button>
        <button class="h-[42px] rounded-[13px] border border-strong bg-panel px-4 text-sm font-semibold hover:bg-raised" onclick={() => (newGroup = true)}>New group</button>
        <button class="new-host h-[42px] rounded-[13px] bg-accent px-[18px] text-sm font-bold text-on-accent hover:bg-accent/90" onclick={() => (section ? onNew('', section.vault.readOnly ? '' : section.vault.id) : onNew(group && group !== NO_GROUP && group !== JUMP_GROUP && group !== FAVORITES ? group : undefined))}>+ New host</button>
      </div>
    </header>

    <form
      class="search flex h-[58px] shrink-0 items-center gap-3 rounded-[18px] bg-panel px-[18px]"
      onsubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <span class="text-subtle"><Icon name="search" size={20} /></span>
      <label class="min-w-0 flex-1">
        <span class="sr-only">Quick connect</span>
        <input
          bind:this={search}
          bind:value={query}
          class="w-full bg-transparent text-base placeholder:text-subtle focus:outline-none focus-visible:outline-none"
          placeholder="user@host, a name, or a tag — Enter connects"
          autocomplete="off"
          spellcheck="false"
          onkeydown={(e) => e.key === 'Escape' && (query = '')}
        />
      </label>
      {#if keybindings.label('quickConnect')}<span class="kbd">{keybindings.label('quickConnect')}</span>{/if}
    </form>

    {#if found > 0}
      <div class="flex flex-wrap items-center gap-3.5 rounded-2xl bg-accent-soft px-[18px] py-3.5 text-[13.5px] text-accent-ink">
        <span class="text-accent-text"><Icon name="import" size={18} /></span>
        <span><strong>Found {found} {found === 1 ? 'host' : 'hosts'}</strong> in ~/.ssh/config that {found === 1 ? "isn't" : "aren't"} saved yet.</span>
        <button class="ml-auto h-8 rounded-[10px] bg-accent-text px-3.5 text-[13px] font-bold text-on-accent hover:opacity-90" onclick={() => onImport('sshconfig')}>Review & import</button>
        <button
          class="-mr-1.5 grid size-8 place-items-center rounded-[10px] text-accent-ink/70 hover:bg-accent-text/10 hover:text-accent-ink"
          aria-label="Hide this reminder"
          title="Hide until ~/.ssh/config has new hosts (they stay in Import)"
          onclick={() => prefs.hideSshConfigHosts(unsaved)}
        >
          <Icon name="x" size={16} />
        </button>
      </div>
    {/if}

    {#if hostStore.all.length || hostStore.sections.length}
      <div role="radiogroup" aria-label="Group" class="flex flex-wrap gap-2">
        <button role="radio" aria-checked={group === null} data-chip="" class="{chip} {group === null ? 'bg-fg text-panel' : 'chip-off'}" onclick={() => pick(null)}>
          All {hostStore.counted}
        </button>
        {#if hostStore.favorites.size}
          {@const favCount = groups.filter((g) => hostStore.favorites.has(g.name)).reduce((n, g) => n + g.hosts.length, 0)}
          <button role="radio" aria-checked={group === FAVORITES} class="{chip} {group === FAVORITES ? 'bg-fg text-panel' : 'chip-off'}" onclick={() => pick(FAVORITES)}>
            <Icon name="star" size={13} /> Favourites {favCount}
          </button>
        {/if}
        {#each groups as g (g.name)}
          {@const fav = hostStore.favorites.has(g.name)}
          <button role="radio" aria-checked={group === g.name} data-chip={g.name} class="{chip} {group === g.name ? 'bg-fg text-panel' : 'chip-off'} {drag?.moved && drag.over === g.name ? 'chip-drop' : ''}" onclick={() => pick(g.name)} oncontextmenu={(e) => openChipMenu(e, g.name)}>
            {#if fav}<span class="text-warning" role="img" aria-label="Favourite"><Icon name="star" size={12} /></span>{/if}
            {g.name} {g.hosts.length}
          </button>
        {/each}
        {#each hostStore.sections as s (s.vault.id)}
          {@const on = group === VAULT + s.vault.id}
          <button role="radio" aria-checked={on} class="{chip} {on ? 'bg-fg text-panel' : 'chip-off'}" title="Vault of {s.vault.teamName}" onclick={() => pick(VAULT + s.vault.id)}>
            <span class={on ? '' : 'text-accent-text'}><Icon name="users" size={13} /></span> {s.vault.name} {s.hosts.length}
            {#if arrivals.count(s.vault.id)}<span class="rounded-full bg-accent px-1.5 text-[10.5px] font-bold text-on-accent">{arrivals.count(s.vault.id)} new</span>{/if}
          </button>
        {/each}
      </div>
    {/if}

    {#if hostStore.loaded && hostStore.all.length === 0 && !group}
      <div class="flex flex-col items-center gap-3 rounded-[20px] bg-panel px-6 py-14 text-center">
        <span class="grid size-12 place-items-center rounded-2xl bg-raised text-subtle"><Icon name="server" size={22} /></span>
        <p class="text-[15px] font-semibold">No saved hosts yet</p>
        <p class="max-w-sm text-sm text-subtle">Add one, import your ~/.ssh/config, or type user@host above and press Enter to connect right away.</p>
      </div>
    {:else if !query && group && !cards.length}
      <p class="py-6 text-center text-sm text-subtle">
        {section ? (section.vault.readOnly ? `No hosts in ${section.vault.name} yet.` : `No hosts in ${section.vault.name} yet. Use + New host, or right-click one of your hosts → Share with team.`) : group === FAVORITES ? 'Your favourite groups have no hosts yet. Drag hosts onto them, or use + New host.' : `No hosts in ${group} yet. Drag a host onto this group, or use + New host.`}
      </p>
    {:else if query && !cards.length}
      <p class="py-6 text-center text-sm text-subtle">
        No saved host matches “{query}”.{#if looksLikeTarget(query.trim())} Press Enter to connect to it.{/if}
      </p>
    {/if}

    <ul class="grid grid-cols-[repeat(auto-fill,minmax(240px,1fr))] gap-4">
      {#each cards as h (h.id)}
        {@const st = hostStatus.state(h.id)}
        {@const off = st === 'down'}
        {@const heading = headings.get(h.id)}
        {#if heading}
          <li class="col-span-full flex items-center gap-2 {h.id === cards[0].id ? '' : 'pt-2'}">
            <h2 class="min-w-0 truncate font-display text-[15px] font-semibold">{heading.name}</h2>
            <span class="text-xs text-subtle">{heading.hosts.length}</span>
            {#if section && !section.vault.readOnly && heading.name !== NO_GROUP}
              <button class="grid size-6 place-items-center rounded-md text-subtle hover:bg-raised hover:text-fg" aria-label="New host in {heading.name}" title="New host in {heading.name}" onclick={() => section && onNew(heading.name, section.vault.id)}><Icon name="plus" size={13} /></button>
            {/if}
          </li>
        {/if}
        <li class="group relative">
          <button
            class="card flex h-full w-full select-none flex-col gap-3.5 rounded-[20px] p-[18px] text-left {h.id === selectedId || picks.has(h.id) ? 'card-selected' : ''} {off ? 'card-off' : 'bg-panel'}"
            title="Click to select (several open together) · double-click or Enter to connect · right-click for more"
            aria-haspopup="menu"
            aria-pressed={picks.has(h.id)}
            onclick={(e) => onCardClick(e, h)}
            onpointerdown={(e) => startDrag(e, h)}
            ondblclick={() => connectOne(h)}
            oncontextmenu={(e) => openMenu(e, h)}
            onkeydown={(e) => onCardKey(e, h)}
          >
            <span class="flex items-center gap-3">
              <HostBadge name={h.name} os={h.os} size={44} dim={off} />
              <span class="flex min-w-0 flex-col">
                <span class="flex min-w-0 items-center gap-2">
                  <span class="truncate text-[15px] font-bold {off ? 'text-subtle' : ''}">{h.name}</span>
                  {#if arrivals.marked(h)}<span class="shrink-0 rounded-full bg-accent-chip px-1.5 text-[10.5px] font-semibold text-accent-ink">New</span>{/if}
                </span>
                <span class="truncate font-mono text-xs text-subtle">{describe(h)}</span>
              </span>
            </span>
            {#if h.tags?.length}
              <span class="flex flex-wrap gap-1.5">
                {#each h.tags as t (t)}<span class="flex h-[22px] items-center rounded-full bg-hop px-2.5 text-[11.5px] font-semibold text-text">{t}</span>{/each}
              </span>
            {/if}
            <span class="mt-auto flex items-center gap-2 text-[12.5px] text-text">
              <StatusDot state={st} label={hostStatus.label(h.id)} />
              <span aria-hidden="true">{hostStatus.label(h.id) || h.group || (asTeam(h) ? 'Team host' : 'Saved host')}</span>
              <span class="ml-auto truncate text-subtle">{auth(h)}</span>
            </span>
          </button>
          <button
            class="absolute top-3 right-3 grid size-8 place-items-center rounded-lg text-subtle opacity-0 group-hover:opacity-100 hover:bg-raised hover:text-fg focus-visible:opacity-100"
            aria-label={hostStore.canEdit(h) ? `Edit ${h.name}` : `My settings for ${h.name}`}
            title={hostStore.canEdit(h) ? 'Edit' : 'My settings'}
            onclick={() => onEdit(h)}
          >
            <Icon name={hostStore.canEdit(h) ? 'edit' : 'gear'} size={15} />
          </button>
        </li>
      {/each}
    </ul>

    {#if pickedHosts.length >= 2}
      <div class="sticky bottom-0 mt-auto flex items-center gap-3 rounded-2xl border border-line bg-panel px-4 py-3 shadow-2xl" role="toolbar" aria-label="Selected hosts">
        <span class="min-w-0 flex-1 truncate text-[13px] text-muted" title={pickedHosts.map((h) => h.name).join(', ')}>
          <span class="font-semibold text-fg">{pickedHosts.length} selected</span> · {pickedHosts.map((h) => h.name).join(', ')}
        </span>
        <button class="shrink-0 text-[13px] text-muted hover:text-fg" onclick={() => picks.clear()}>Clear</button>
        {#if hostStore.writable.length && ownPicked.length}
          <button class="shrink-0 rounded-xl border border-line px-3 py-2 text-[13px] text-muted hover:bg-raised hover:text-fg" onclick={() => sharing.start(ownPicked, false, { done: () => picks.clear() })}>Share…</button>
        {/if}
        <button class="shrink-0 rounded-xl border border-line px-3 py-2 text-[13px] text-muted hover:bg-raised hover:text-fg" title="Each host in its own tab" onclick={() => openPicked('tabs')}>Open as tabs</button>
        <button
          class="shrink-0 rounded-xl bg-accent px-3 py-2 text-[13px] font-semibold text-on-accent hover:bg-accent/90"
          title={pickedHosts.length > MAX_PANES ? `One tab holds ${MAX_PANES} panes: the first ${MAX_PANES} open` : 'All in one tab, side by side, ready to broadcast'}
          onclick={() => openPicked('split')}>Open {Math.min(pickedHosts.length, MAX_PANES)} in split</button
        >
      </div>
    {/if}
  </main>

  {@render editor?.()}
  {/if}
</div>

{#if drag?.moved}
  <div class="pointer-events-none fixed z-50 rounded-xl bg-accent px-3 py-1.5 text-[13px] font-bold text-on-accent shadow-lg" style="left:{drag.x + 12}px;top:{drag.y + 12}px" aria-hidden="true">{drag.host.name}</div>
{/if}
{#if menu}
  <ContextMenu x={menu.x} y={menu.y} label="Actions for {menu.host.name}" items={menuItems(menu.host)} onClose={() => (menu = null)} />
{/if}
{#if chipMenu}
  <ContextMenu x={chipMenu.x} y={chipMenu.y} label="Actions for {chipMenu.name}" items={chipMenuItems(chipMenu.name)} onClose={() => (chipMenu = null)} />
{/if}
{#if renaming}
  {@const from = renaming}
  <PromptDialog
    title="Rename group"
    label="Name"
    initial={from}
    hint="The name of another group moves these hosts into it."
    submitLabel="Rename"
    onSubmit={async (to) => {
      await hostStore.renameGroup(from, to)
      if (group === from) group = hostStore.findGroup(to.trim()) ?? null
    }}
    onClose={() => (renaming = null)}
  />
{/if}
{#if newGroup}
  <PromptDialog
    title="New group"
    label="Name"
    initial=""
    hint={groupHint}
    places={hostStore.groupPlaces(groupHint)}
    place={section && !section.vault.readOnly ? section.vault.id : ''}
    submitLabel="Create"
    onSubmit={(name, vaultId) => {
      if (vaultId) {
        if (name.trim()) onNew(name.trim(), vaultId)
        return
      }
      const created = hostStore.createGroup(name)
      if (created) group = created
    }}
    onClose={() => (newGroup = false)}
  />
{/if}

{#if newKey}
  <KeyGenerator onClose={() => (newKey = false)} onAddToServer={(k) => (keyForServer = k)} />
{/if}
{#if keyForServer}
  <KeyToServer sshKey={keyForServer} onClose={() => (keyForServer = null)} />
{/if}

<style>
  .search {
    box-shadow:
      0 1px 2px rgb(16 24 40 / 0.05),
      0 10px 30px rgb(16 24 40 / 0.07);
  }
  .card {
    box-shadow:
      0 1px 2px rgb(16 24 40 / 0.05),
      0 8px 24px rgb(16 24 40 / 0.06);
    outline-offset: 3px;
  }
  :global(:root:not([data-theme='light'])) .card,
  :global(:root:not([data-theme='light'])) .search {
    box-shadow: inset 0 0 0 1px var(--color-line);
  }
  .card-selected {
    box-shadow:
      0 0 0 2px var(--color-accent),
      0 10px 30px color-mix(in srgb, var(--color-accent) 20%, transparent) !important;
  }
  .card-off {
    background: var(--color-raised);
    box-shadow: inset 0 0 0 1px var(--color-line);
  }
  .chip-off {
    background: var(--color-panel);
    color: var(--color-text);
    box-shadow: inset 0 0 0 1px var(--color-line);
  }
  .chip-drop {
    background: var(--color-accent-soft);
    box-shadow: 0 0 0 2px var(--color-accent);
  }
  .new-host {
    box-shadow: 0 6px 18px color-mix(in srgb, var(--color-accent) 20%, transparent);
  }
</style>
