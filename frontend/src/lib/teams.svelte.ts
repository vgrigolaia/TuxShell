import { Events } from '@wailsio/runtime'
import { SvelteMap } from 'svelte/reactivity'
import * as TeamService from '../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/teamservice'
import type { TeamInvite, TeamsView, TeamView, WaitingTeam } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/models'
import * as TeamHostService from '../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/teamhostservice'
import { errorMessage, hostStore, type Host } from './hosts.svelte'
import { layouts } from './layouts.svelte'
import { workspace } from './workspace.svelte'

export type { TeamInvite, TeamView, WaitingTeam }

const sentence = (e: unknown) => {
  const msg = errorMessage(e)
  return msg.charAt(0).toUpperCase() + msg.slice(1)
}

/** The teams on the Sync & Teams page. No key or invite code is kept here longer than the page shows it. */
class Teams {
  view = $state<TeamsView>({ ready: false, error: '', teams: [], waiting: [], unconfirmed: [], gone: [] })
  busy = $state(false)
  error = $state('')

  start() {
    void this.refresh()
    const offs = ['sync:status', 'sync:changed'].map((name) => Events.On(name, () => void this.refresh()))
    return () => offs.forEach((off) => off())
  }

  async refresh() {
    try {
      this.view = await TeamService.List()
    } catch {
      // keep the last view
    }
  }

  /** The email of an account in any of the teams, "" if it isn't known. */
  email(account: string): string {
    for (const t of this.view.teams ?? []) for (const m of t.members ?? []) if (m.account === account) return m.email
    return ''
  }

  /** Runs an action; undefined when it failed (the reason is in error). */
  async act<T>(f: () => Promise<T>): Promise<{ value: T } | undefined> {
    this.busy = true
    this.error = ''
    try {
      const value = await f()
      await Promise.all([this.refresh(), hostStore.load()])
      return { value }
    } catch (e) {
      this.error = sentence(e)
      return undefined
    } finally {
      this.busy = false
    }
  }
}

export const teams = new Teams()

/** What Go says when a teammate changed where a host connects (hosts.TargetChangedError). */
export interface TargetChange {
  hostId: number
  name: string
  before: string
  target: string
  changedBy: string
}

interface Question extends TargetChange {
  answer: (approved: boolean) => void
}

/** Asks before a changed team host is used again. Go refuses to connect until Approve, whatever happens here. */
class ChangedHosts {
  queue = $state<Question[]>([])
  private asked = new Map<number, Promise<boolean>>()

  /** Shows the change; true once the user accepted it. Several panes of one host share one question. */
  ask(c: TargetChange): Promise<boolean> {
    const open = this.asked.get(c.hostId)
    if (open) return open
    const p = new Promise<boolean>((resolve) => {
      this.queue = [...this.queue, { ...c, answer: resolve }]
    }).finally(() => this.asked.delete(c.hostId))
    this.asked.set(c.hostId, p)
    return p
  }

  /** keep uses what the user saved for the host also for the new target. Throws when Go refuses. */
  async approve(q: Question, keep: boolean) {
    await TeamHostService.Approve(q.hostId, q.target, keep)
    await hostStore.load()
    this.close(q, true)
  }

  close(q: Question, approved = false) {
    this.queue = this.queue.filter((x) => x.hostId !== q.hostId)
    q.answer(approved)
  }

  /** Runs f; if a changed team host stops it, asks and runs it once more after a yes. */
  async around<T>(f: () => Promise<T>): Promise<T> {
    try {
      return await f()
    } catch (e) {
      const c = changeOf(e)
      if (!c || !(await this.ask(c))) throw e
      return f()
    }
  }

  /** Asks first if the host is already known to have changed; the host as it is after a yes, or undefined. */
  async settle(h: Host): Promise<Host | undefined> {
    const t = hostStore.team.find((x) => x.id === h.id)
    if (!t?.changed) return h
    const ok = await this.ask({ hostId: t.id, name: t.name, before: t.before, target: t.target, changedBy: t.changedBy })
    return ok ? hostStore.get(h.id) : undefined
  }
}

export const changedHosts = new ChangedHosts()

/** Hosts teammates shared since the user last looked. Go remembers them, so they are still new after a restart. */
class Arrivals {
  /** The hosts last shown as new, by vault, so they stay marked while the user looks at them. */
  private shown = new SvelteMap<string, Set<number>>()
  /** A vault Home should open. */
  open = $state('')

  list = $derived(hostStore.sections.map((s) => ({ vault: s.vault, hosts: s.hosts.filter((h) => h.new) })).filter((a) => a.hosts.length > 0))

  count(vaultId: string): number {
    return this.list.find((a) => a.vault.id === vaultId)?.hosts.length ?? 0
  }

  marked(h: Host): boolean {
    const t = hostStore.team.find((x) => x.id === h.id)
    return !!t && (t.new || !!this.shown.get(t.vaultId)?.has(t.id))
  }

  /** The user was shown the new hosts of a vault. */
  async seen(vaultId: string) {
    const fresh = hostStore.team.filter((h) => h.vaultId === vaultId && h.new)
    if (!fresh.length) return
    this.shown.set(vaultId, new Set(fresh.map((h) => h.id)))
    for (const h of fresh) h.new = false
    try {
      await TeamHostService.MarkSeen(vaultId)
    } catch {
      // they are shown as new once more after the next load
    }
  }
}

export const arrivals = new Arrivals()

/** The change in an error from Go, if that is what it is about. */
export function changeOf(e: unknown): TargetChange | undefined {
  const c = (e as { cause?: Partial<TargetChange> } | null)?.cause
  return c && typeof c === 'object' && c.hostId && typeof c.target === 'string' && typeof c.before === 'string' ? (c as TargetChange) : undefined
}

/** The "Share with team" and "Move to team" window. */
class Sharing {
  open = $state<{ hosts: Host[]; move: boolean; group?: string; done?: () => void } | null>(null)

  /** group names the hosts when they are a whole group; done runs after they were shared. */
  start(hosts: Host[], move: boolean, { group, done }: { group?: string; done?: () => void } = {}) {
    if (hosts.length) this.open = { hosts, move, group, done }
  }

  /** Copies or moves the hosts. After a move, open tabs and saved layouts use the team hosts. */
  async share(vaultId: string, ids: number[], move: boolean, jumps: boolean, users: boolean) {
    const made = (await TeamHostService.Share(vaultId, ids, { move, jumps, users })) ?? []
    await hostStore.load()
    if (!move) return
    const moved = new Map(made.map((m) => [m.from, m.id]))
    workspace.replaceHosts(moved)
    layouts.replaceHosts(moved)
  }
}

export const sharing = new Sharing()
