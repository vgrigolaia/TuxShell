<script lang="ts">
  import TerminalPane from './TerminalPane.svelte'
  import RdpPane from './RdpPane.svelte'
  import Icon from './Icon.svelte'
  import { workspace, type Pane } from '../workspace.svelte'
  import { MAX_PANES, dividers, drag, paneRects, type Divider } from '../layout'
  import { describe, hostStore } from '../hosts.svelte'
  import type { PaneActions } from '../tabs'
  import { isTerminalReport } from '../broadcast'
  import { closer } from '../close.svelte'
  import { prefs } from '../settings.svelte'
  import { keybindings } from '../keybindings.svelte'
  import { profileBackground } from '../schemes'
  import { backgroundImages, paneProfile } from '../profiles.svelte'

  interface Props {
    /** Registered so clipboard history can paste into the focused pane. */
    refs: Record<number, TerminalPane>
    /** Right-click menu actions for a pane. */
    actions: (paneId: number) => PaneActions
  }
  let { refs = $bindable(), actions }: Props = $props()

  let area: HTMLDivElement
  const tileBtn = 'grid size-6 shrink-0 place-items-center rounded-md text-subtle hover:bg-hop hover:text-fg aria-pressed:text-accent-text'
  // The bell icon clears once the pane is looked at.
  $effect(() => {
    for (const pane of workspace.panes) {
      if (!pane.bell) continue
      const at = placement(pane)
      if (at?.visible && at.focused) workspace.updatePane(pane.id, { bell: false })
    }
  })

  // Every pane is rendered exactly once, keyed by id; tabs only decide where
  // it sits. Merging or splitting tabs therefore never restarts a session.
  function placement(pane: Pane) {
    const tab = workspace.tabOf(pane.id)
    if (!tab) return null
    // A maximized pane fills the tab; the others stay mounted but hidden.
    const max = tab.maximized
    return {
      tab,
      rect: max === pane.id ? { left: 0, top: 0, width: 100, height: 100 } : (paneRects(tab.tree).get(pane.id) ?? { left: 0, top: 0, width: 100, height: 100 }),
      visible: tab.key === workspace.activeKey && (max === null || max === pane.id),
      maximized: max === pane.id,
      split: tab.paneIds.length > 1,
      focused: tab.activePane === pane.id,
      broadcasting: tab.broadcast && !tab.excluded.includes(pane.id),
      excluded: tab.broadcast && tab.excluded.includes(pane.id),
    }
  }

  // Typing in a broadcasting pane goes to every included, still-connected pane.
  function broadcastInput(paneId: number, data: string): boolean {
    const targets = workspace.broadcastTargets(paneId)
    if (!targets || isTerminalReport(data)) return false
    // Read-only panes stay untouched, broadcast included.
    for (const id of targets) {
      const p = workspace.pane(id)
      if (p && !p.exited && !p.readOnly) refs[id]?.send(data)
    }
    return true
  }

  const activeDividers = $derived(workspace.activeTab && workspace.activeTab.maximized === null ? dividers(workspace.activeTab.tree) : [])

  function setSize(d: Divider, pos: number) {
    const tab = workspace.activeTab
    if (tab) workspace.setLayout(tab.key, drag(tab.tree, d, pos))
  }

  // Dragging a pane by its header onto another pane of the tab swaps them.
  let dragging = $state<number | null>(null)
  let dropOn = $state<number | null>(null)

  function onHeaderDown(e: PointerEvent, paneId: number) {
    const tab = workspace.tabOf(paneId)
    // Buttons in the header keep their clicks; a single pane has nothing to swap with.
    if (e.button !== 0 || !tab || tab.paneIds.length < 2 || tab.maximized !== null || (e.target as HTMLElement).closest('button')) return
    const x0 = e.clientX
    const y0 = e.clientY
    const target = (ev: PointerEvent) => {
      const el = document.elementFromPoint(ev.clientX, ev.clientY)?.closest<HTMLElement>('[data-pane-id]')
      const id = el ? Number(el.dataset.paneId) : NaN
      return tab.paneIds.includes(id) && id !== paneId ? id : null
    }
    const move = (ev: PointerEvent) => {
      if (dragging === null && Math.hypot(ev.clientX - x0, ev.clientY - y0) < 6) return
      dragging = paneId
      dropOn = target(ev)
    }
    const up = (ev: PointerEvent) => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      if (dragging !== null) {
        const to = target(ev)
        if (to !== null) workspace.swapPanes(paneId, to)
      }
      dragging = null
      dropOn = null
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
  }

  function onDividerDown(e: PointerEvent, d: Divider) {
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    workspace.resizing = true
    const move = (ev: PointerEvent) => {
      const r = area.getBoundingClientRect()
      setSize(d, d.axis === 'x' ? (ev.clientX - r.left) / r.width : (ev.clientY - r.top) / r.height)
    }
    const up = () => {
      el.removeEventListener('pointermove', move)
      el.removeEventListener('pointerup', up)
      el.removeEventListener('pointercancel', up)
      workspace.resizing = false
    }
    el.addEventListener('pointermove', move)
    el.addEventListener('pointerup', up)
    el.addEventListener('pointercancel', up)
  }

  // Arrow keys nudge a focused divider by 5%.
  function onDividerKey(e: KeyboardEvent, d: Divider) {
    const step = { ArrowLeft: -0.05, ArrowUp: -0.05, ArrowRight: 0.05, ArrowDown: 0.05 }[e.key]
    if (step === undefined) return
    e.preventDefault()
    setSize(d, d.at / 100 + step)
  }
</script>

<!-- -m-[5px]: each tile pads 5px, so neighbours sit 10px apart and the outer
     edges line up with the panel padding. -->
<div bind:this={area} id="terminal-area" role="tabpanel" aria-labelledby="tab-{workspace.activeKey}" class="relative -m-[5px] min-h-0 flex-1">
  {#each workspace.panes as pane (pane.id)}
    {@const at = placement(pane)}
    {#if at}
      {@const host = pane.source.kind === 'host' ? hostStore.get(pane.source.hostId) : undefined}
      {@const jumps = host?.proxyJump ? host.proxyJump.split(',').map((j) => j.trim()).filter(Boolean) : []}
      {@const profile = paneProfile(pane.source)}
      {@const image = backgroundImages.url(profile.background)}
      {@const paneBackground = profileBackground(profile)}
      <!-- Focus follows clicks and keyboard focus inside the pane. -->
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="absolute p-[5px]"
        class:hidden={!at.visible}
        data-pane-id={pane.id}
        style:left="{at.rect.left}%"
        style:top="{at.rect.top}%"
        style:width="{at.rect.width}%"
        style:height="{at.rect.height}%"
        onpointerdown={() => workspace.focusPane(pane.id)}
        onfocusin={() => workspace.focusPane(pane.id)}
      >
        <section
          aria-label="{pane.title} terminal"
          class="group/tile flex h-full flex-col overflow-hidden rounded-[14px] border-[1.5px] bg-field transition-[border-color,box-shadow] {at.split && at.focused
            ? 'tile-focused border-accent'
            : at.broadcasting
              ? 'border-accent-line'
              : 'border-line'} {at.excluded || dragging === pane.id ? 'opacity-70' : ''} {dropOn === pane.id ? 'ring-2 ring-accent' : ''}"
        >
          <!-- A profile's header colour tints the header and marks its left edge. -->
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <header
            onpointerdown={(e) => onHeaderDown(e, pane.id)}
            class="flex h-9 shrink-0 items-center gap-2 overflow-hidden border-b border-line px-3 py-1.5 text-xs {at.split && !at.maximized ? 'cursor-grab' : ''} {dragging === pane.id ? 'cursor-grabbing' : ''}"
            style:background={profile.headerColor ? `color-mix(in srgb, ${profile.headerColor} 18%, transparent)` : undefined}
            style:box-shadow={profile.headerColor ? `inset 3px 0 0 ${profile.headerColor}` : undefined}
          >
            <span class="size-2 shrink-0 rounded-full {pane.exited ? 'border-2 border-warning' : 'bg-success'}" aria-hidden="true"></span>
            <span class="min-w-0 shrink truncate font-semibold {at.focused ? 'text-fg' : 'text-text'}">
              {#if at.maximized}<span class="font-normal text-accent-text">{at.tab.paneIds.length - 1} hidden · </span>{/if}{pane.source.kind === 'shell' && !pane.customTitle ? 'Local shell' : pane.title}
            </span>
            {#if host?.protocol === 'serial'}
              <span class="hop ml-1.5 min-w-0 truncate {at.focused ? 'hop-active' : ''}">{describe(host)}</span>
            {:else if pane.source.kind === 'host'}
              <!-- The route the connection takes: you → jump host(s) → this host. -->
              <span class="ml-1.5 flex min-w-0 shrink items-center gap-1 overflow-hidden" aria-label="Route: {['you', ...jumps, pane.title].join(' to ')}">
                <span class="hop shrink-0">{pane.loginUser || host?.user || 'you'}</span><span class="text-subtle" aria-hidden="true">→</span>
                {#each jumps as j (j)}
                  <span class="hop tint-lime min-w-0 shrink truncate">{j}</span><span class="text-subtle" aria-hidden="true">→</span>
                {/each}
                <span class="hop truncate {at.focused ? 'hop-active' : ''}">{host?.hostname || pane.title}</span>
              </span>
            {:else if pane.termTitle}
              <span class="ml-1.5 truncate font-mono text-[11px] text-subtle">{pane.termTitle}</span>
            {/if}
            {#if pane.bell}<span class="shrink-0 text-warning" role="img" aria-label="bell rang"><Icon name="bell" size={12} /></span>{/if}
            <span class="flex-1"></span>
            {#if at.broadcasting || at.excluded}
              <button
                class="hop shrink-0 {at.broadcasting ? 'hop-active' : ''} hover:brightness-125"
                aria-pressed={at.broadcasting}
                aria-label="{at.broadcasting ? 'Exclude' : 'Include'} {pane.title} {at.broadcasting ? 'from' : 'in'} multi-exec"
                title={at.broadcasting ? 'Receiving typing — click to exclude' : 'Excluded — click to include'}
                onclick={() => workspace.toggleExcluded(pane.id)}
              >
                {at.broadcasting ? 'receiving' : 'excluded'}
              </button>
            {/if}
            {#if pane.readOnly && pane.source.kind !== 'rdp'}
              <!-- Shown while on, so a locked pane is never mistaken for a frozen one. -->
              <button class="{tileBtn} text-warning hover:text-warning" aria-pressed="true" aria-label="Allow typing in {pane.title}" title="Read only: typing is ignored. Click to allow typing" onclick={() => workspace.updatePane(pane.id, { readOnly: false })}>
                <Icon name="lock" size={13} />
              </button>
            {/if}
            <!-- Tile actions show on hover/focus to keep headers calm, as in the design. -->
            <span class="hidden shrink-0 items-center gap-0.5 group-focus-within/tile:flex group-hover/tile:flex">
              {#if host?.protocol === 'serial' && !pane.readOnly && !pane.exited}
                <button class={tileBtn} aria-label="Send break to {pane.title}" title="Send break: stops a network device while it starts" onclick={() => void (refs[pane.id] as TerminalPane | undefined)?.sendBreak()}>
                  <Icon name="zap" size={13} />
                </button>
              {/if}
              {#if !pane.readOnly && pane.source.kind !== 'rdp'}
                <button class={tileBtn} aria-pressed="false" aria-label="Make {pane.title} read only" title="Read only: ignore typing in this pane" onclick={() => workspace.updatePane(pane.id, { readOnly: true })}>
                  <Icon name="lock" size={13} />
                </button>
              {/if}
              {#if at.tab.paneIds.length < MAX_PANES}
                <button class={tileBtn} aria-label="Split {pane.title} right" title={keybindings.title('Split right', 'splitRight')} onclick={() => actions(pane.id).split?.('row')}>
                  <Icon name="splitRight" size={13} />
                </button>
                <button class={tileBtn} aria-label="Split {pane.title} down" title={keybindings.title('Split down', 'splitDown')} onclick={() => actions(pane.id).split?.('column')}>
                  <Icon name="splitDown" size={13} />
                </button>
              {/if}
              {#if at.split}
                <button
                  class={tileBtn}
                  aria-label="Multi-exec: type into all tiles"
                  aria-pressed={at.tab.broadcast}
                  title={keybindings.title('Multi-exec: type into all tiles', 'broadcast')}
                  onclick={() => workspace.toggleBroadcast(at.tab.key)}
                >
                  <Icon name="broadcast" size={13} />
                </button>
                <button
                  class={tileBtn}
                  aria-label="{at.maximized ? 'Restore split' : 'Maximize'} {pane.title}"
                  aria-pressed={at.maximized}
                  title={keybindings.title(at.maximized ? 'Restore split' : 'Maximize pane', 'maximize')}
                  onclick={() => workspace.toggleMaximized(pane.id)}
                >
                  <Icon name={at.maximized ? 'restore' : 'maximize'} size={12} />
                </button>
                <button class={tileBtn} aria-label="Move {pane.title} to its own tab" title="Move to own tab" onclick={() => workspace.detachPane(pane.id)}>
                  <Icon name="detach" size={12} />
                </button>
              {/if}
              <button class={tileBtn} aria-label="Close {pane.title}" title={keybindings.title('Close', 'closePane')} onclick={() => closer.closePane(pane.id)}>
                <Icon name="x" size={12} />
              </button>
            </span>
          </header>
          <!-- A chosen colour scheme paints the terminal body only, so the header
               keeps theme colours and stays readable. -->
          <div class="relative min-h-0 flex-1 py-2 pl-3" style:background={paneBackground}>
            {#if image}
              <!-- Background image, covered by the scheme's colour at the profile's shade. -->
              <div class="pointer-events-none absolute inset-0 bg-cover bg-center" style:background-image="url({image})" aria-hidden="true"></div>
              <div
                class="pointer-events-none absolute inset-0 {paneBackground ? '' : 'bg-field'}"
                style:background={paneBackground}
                style:opacity={profile.backgroundShade / 100}
                aria-hidden="true"
              ></div>
            {/if}
            {#if pane.source.kind === 'rdp'}
              <RdpPane
                paneId={pane.id}
                hostId={pane.source.hostId}
                visible={at.visible}
                focused={at.visible && at.focused}
                onStart={() => workspace.updatePane(pane.id, { exited: false, startedAt: Date.now() })}
                onExit={() => workspace.updatePane(pane.id, { exited: true })}
              />
            {:else}
            <TerminalPane
              bind:this={refs[pane.id]}
              source={pane.source}
              visible={at.visible}
              focused={at.visible && at.focused}
              onStart={(session) => workspace.updatePane(pane.id, { exited: false, startedAt: Date.now(), session })}
              onInput={(data) => broadcastInput(pane.id, data)}
              onLogin={(user) => workspace.updatePane(pane.id, { loginUser: user })}
              onTitle={(title) =>
                workspace.updatePane(pane.id, pane.source.kind === 'shell' && !pane.customTitle ? { title, termTitle: title } : { termTitle: title })}
              onSize={(cols, rows) => workspace.updatePane(pane.id, { size: `${cols}×${rows}` })}
              onExit={() => workspace.updatePane(pane.id, { exited: true, session: '' })}
              onEnded={() => prefs.value.terminal.closeOnExit && workspace.closePane(pane.id)}
              onCwd={(cwd) => cwd !== pane.cwd && workspace.updatePane(pane.id, { cwd })}
              onBell={() => {
                if (!(at.visible && at.focused)) workspace.updatePane(pane.id, { bell: true })
              }}
              readOnly={pane.readOnly}
              showScrollbar={pane.showScrollbar}
              split={at.split}
              maximized={at.maximized}
              actions={actions(pane.id)}
            />
            {/if}
          </div>
        </section>
      </div>
    {/if}
  {/each}

  {#each activeDividers as d (d.path)}
    <!-- A focusable separator with a value is an interactive widget in ARIA
         (window splitter pattern); Svelte's checker treats every separator as static. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div
      role="separator"
      tabindex="0"
      aria-orientation={d.axis === 'x' ? 'vertical' : 'horizontal'}
      aria-label="Resize panes"
      aria-valuenow={Math.round(((d.at - d.start) / d.size) * 100)}
      aria-valuemin={0}
      aria-valuemax={100}
      class="group absolute z-20 {d.axis === 'x' ? 'w-2 -translate-x-1/2 cursor-col-resize' : 'h-2 -translate-y-1/2 cursor-row-resize'}"
      style:left="{d.axis === 'x' ? d.at : d.from}%"
      style:top="{d.axis === 'y' ? d.at : d.from}%"
      style:width={d.axis === 'y' ? `${d.length}%` : undefined}
      style:height={d.axis === 'x' ? `${d.length}%` : undefined}
      onpointerdown={(e) => onDividerDown(e, d)}
      onkeydown={(e) => onDividerKey(e, d)}
    >
      <span class="absolute rounded-full bg-accent opacity-0 transition-opacity group-hover:opacity-60 group-focus-visible:opacity-100 {d.axis === 'x' ? 'inset-y-2 left-1/2 w-0.5 -translate-x-1/2' : 'inset-x-2 top-1/2 h-0.5 -translate-y-1/2'}"></span>
    </div>
  {/each}
</div>
