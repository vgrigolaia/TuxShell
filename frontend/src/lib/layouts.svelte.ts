import type { Layout, LayoutPane, LayoutTab } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/settings/models'
import { asksUser, hostStore } from './hosts.svelte'
import { checkTree, fromOrientation, mapPanes, type Node, type Orientation } from './layout'
import { notices } from './notices.svelte'
import { prefs } from './settings.svelte'
import type { Source } from './tabs'
import { workspace, type Pane } from './workspace.svelte'

export type { Layout }

const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()

/** What a pane runs, as a layout stores it (nothing typed or shown in it). */
function paneOf(p: Pane): LayoutPane {
  const pane: LayoutPane = { kind: p.source.kind, hostId: 0, user: '', target: '', title: p.customTitle ? p.title : '' }
  const s = p.source
  if (s.kind === 'host') return { ...pane, hostId: s.hostId, user: p.loginUser || s.user || '' }
  if (s.kind === 'rdp') return { ...pane, hostId: s.hostId }
  if (s.kind === 'target') return { ...pane, target: s.target }
  return pane
}

/** The source to open for a stored pane, or null when its host is gone. */
function sourceOf(p: LayoutPane): { source: Source; title: string } | null {
  if (p.kind === 'shell') return { source: { kind: 'shell' }, title: 'Local shell' }
  if (p.kind === 'target' && p.target) return { source: { kind: 'target', target: p.target }, title: p.target }
  const h = hostStore.get(p.hostId)
  if (!h) return null
  if (p.kind === 'rdp' && h.protocol === 'rdp') return { source: { kind: 'rdp', hostId: h.id }, title: h.name }
  if (p.kind === 'host' && h.protocol !== 'rdp')
    return { source: p.user ? { kind: 'host', hostId: h.id, user: p.user } : { kind: 'host', hostId: h.id, askUser: asksUser(h) }, title: h.name }
  return null
}

/** Saved sets of tabs (settings.layouts): save the open ones, open them again in one go. */
class Layouts {
  list = $derived(prefs.value.layouts ?? [])

  find(name: string): Layout | undefined {
    return this.list.find((l) => same(l.name, name.trim()))
  }

  /** The given tabs as they are now, in tab order. */
  snapshot(keys: number[]): LayoutTab[] {
    return workspace.tabs
      .filter((t) => keys.includes(t.key))
      .map((t) => {
        const ids = t.paneIds.filter((id) => workspace.pane(id))
        return {
          name: t.name,
          // Older TuxShell versions read these two; the tree is the real split.
          orientation: 'row',
          sizes: [],
          // Panes are stored by their index in panes.
          tree: mapPanes(t.tree, (id) => ids.indexOf(id)) as LayoutTab['tree'],
          panes: ids.map((id) => paneOf(workspace.pane(id)!)),
        }
      })
  }

  /** Saves tabs under name; a layout with that name (any case) is replaced in place. */
  save(name: string, keys: number[]) {
    name = name.trim()
    const tabs = this.snapshot(keys)
    if (!name || !tabs.length) return
    const old = this.find(name)
    // Keep the id when replacing, so sync sees the same layout changed (not a new one).
    const layout: Layout = { id: old?.id, name, startup: old?.startup ?? false, tabs }
    prefs.setLayouts(old ? this.list.map((l) => (l === old ? layout : l)) : [...this.list, layout])
  }

  /** Renames a layout; false when another one already has the name. */
  rename(from: string, to: string): boolean {
    to = to.trim()
    if (!to) return true
    if (this.find(to) && !same(from, to)) return false
    prefs.setLayouts(this.list.map((l) => (l.name === from ? { ...l, name: to } : l)))
    return true
  }

  remove(name: string) {
    prefs.setLayouts(this.list.filter((l) => l.name !== name))
  }

  /** Hosts that moved to a team vault have new ids. */
  replaceHosts(ids: Map<number, number>) {
    if (!this.list.some((l) => l.tabs?.some((t) => t.panes?.some((p) => ids.has(p.hostId))))) return
    prefs.setLayouts(
      this.list.map((l) => ({ ...l, tabs: (l.tabs ?? []).map((t) => ({ ...t, panes: (t.panes ?? []).map((p) => ({ ...p, hostId: ids.get(p.hostId) ?? p.hostId })) })) })),
    )
  }

  /** Marks one layout to open at startup (on), or none. */
  setStartup(name: string, on: boolean) {
    prefs.setLayouts(this.list.map((l) => ({ ...l, startup: on && l.name === name })))
  }

  /** Opens the layout's tabs after the current one; the first of them is shown. */
  open(layout: Layout) {
    const skipped = this.openTabs(layout.tabs ?? [])
    if (skipped)
      notices.show(`${skipped === 1 ? '1 pane' : `${skipped} panes`} of “${layout.name}” didn’t open: ${skipped === 1 ? 'its host was' : 'their hosts were'} deleted.`)
  }

  /** Opens a copy of a tab right after it: the same hosts, users, split and names, as new connections. */
  duplicate(key: number) {
    const tabs = this.snapshot([key])
    if (!tabs.length) return
    workspace.activeKey = key
    this.openTabs(tabs)
  }

  /** Opens tabs after the current one and shows the first; returns how many panes were left out. */
  private openTabs(tabs: LayoutTab[]): number {
    let skipped = 0
    let first: number | null = null
    for (const t of tabs) {
      const stored = t.panes ?? []
      const panes = stored.flatMap((p) => {
        const s = sourceOf(p)
        if (!s) skipped++
        return s ? [{ ...s, custom: p.title }] : []
      })
      if (!panes.length) continue
      const [head, ...rest] = panes
      workspace.openTab(head.source, head.title)
      const key = workspace.activeKey
      first ??= key
      for (const p of rest) workspace.splitTab(key, p.source, p.title, 'row')
      const tab = workspace.tabs.find((x) => x.key === key)
      if (!tab) continue
      const ids = [...tab.paneIds]
      // The saved split when nothing was left out: the tree, or an older layout's orientation and shares.
      let tree: Node | null = null
      if (panes.length === stored.length) {
        const saved = t.tree ? checkTree(t.tree, ids.map((_, i) => i)) : null
        tree = saved ? mapPanes(saved, (i) => ids[i]) : fromOrientation(ids, (t.orientation || 'row') as Orientation, t.sizes ?? [])
      }
      if (tree) workspace.setLayout(key, tree)
      if (t.name) workspace.renameTab(key, t.name)
      panes.forEach((p, i) => p.custom && workspace.renamePane(ids[i], p.custom))
    }
    if (first !== null) workspace.activeKey = first
    return skipped
  }

  /** The layout marked "Open at startup", if any. */
  get startup(): Layout | undefined {
    return this.list.find((l) => l.startup)
  }
}

export const layouts = new Layouts()
