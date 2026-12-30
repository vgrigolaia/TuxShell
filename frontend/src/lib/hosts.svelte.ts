import * as HostService from '../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/service'
import * as TeamHostService from '../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/teamhostservice'
import type { Host, Own, SharedHost, TeamHost, VaultInfo } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/models'
import { prefs } from './settings.svelte'
import type { Source } from './tabs'

export type { Host, TeamHost, VaultInfo }

/** Mirrors hosts.TeamIDBase: ids above it are hosts, snippets and tunnels of team vaults. */
const TEAM_ID_BASE = 2 ** 40
export const isTeamId = (id: number) => id > TEAM_ID_BASE

/** The host as a team host, or undefined for one of the user's own. A new host that will go to a vault counts too. */
export function asTeam(h: Host | undefined): TeamHost | undefined {
  return h && (h as Partial<TeamHost>).vaultId ? (h as TeamHost) : undefined
}

/** One team vault with its hosts, as the lists show it. */
export interface VaultSection {
  vault: VaultInfo
  hosts: TeamHost[]
  groups: HostGroup[]
}

export interface HostGroup {
  name: string
  hosts: Host[]
}

/** A field-level error from the Go validator, or a general one. */
export interface SaveError {
  field?: string
  message: string
}

/** An empty host for a team vault. */
export const emptyTeamHost = (vaultId: string): TeamHost => ({ ...emptyHost(), vaultId, target: '', changed: false, before: '', changedBy: '', addedBy: '', sharedUser: '', ownUser: '', new: false })

export const emptyHost = (): Host => ({
  id: 0,
  name: '',
  group: '',
  alias: '',
  hostname: '',
  user: '',
  port: 22,
  proxyJump: '',
  identityFile: '',
  passwordRef: '',
  tags: [],
  os: '',
  passwordSaved: false,
  profile: '',
  protocol: 'ssh',
  rdp: defaultRDP(),
  rdpCert: '',
})

/** Mirrors hosts.DefaultRDP. */
export const defaultRDP = (): Host['rdp'] => ({
  domain: '',
  window: 'window',
  size: 'fit',
  width: 1600,
  height: 900,
  multimon: false,
  clipboard: true,
  folders: [],
  homeFolder: false,
  sound: 'local',
  microphone: false,
  quality: 'balanced',
  gateway: { host: '', port: 443, user: '', domain: '' },
  printers: false,
  smartCards: false,
  usb: [],
  remoteApp: { program: '', name: '', args: '' },
})

/** Name of the automatic group holding jump hosts. */
export const JUMP_GROUP = 'Jump hosts'

/** Shown for hosts without a group; not a real group name. */
export const NO_GROUP = 'Ungrouped'

const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()

class HostStore {
  /** The user's own hosts. Import, export and group editing use only these. */
  list = $state<Host[]>([])
  /** Hosts of the team vaults on this computer. */
  team = $state<TeamHost[]>([])
  vaults = $state<VaultInfo[]>([])
  /** Everything that can be connected to. */
  all = $derived<Host[]>([...this.list, ...this.team])
  /** How many: the user's own, and those of teams apart, since a shared host is there as the team's copy too. */
  counted = $derived(this.team.length ? `${this.list.length} + ${this.team.length} team` : `${this.list.length}`)
  /** Vaults the user may change. */
  writable = $derived(this.vaults.filter((v) => !v.readOnly))
  sections = $derived.by<VaultSection[]>(() =>
    this.vaults.map((vault) => {
      const hosts = this.team.filter((h) => h.vaultId === vault.id)
      const byName = new Map<string, Host[]>()
      // Go sorts them by group, those without one last.
      for (const h of hosts) byName.set(h.group || NO_GROUP, [...(byName.get(h.group || NO_GROUP) ?? []), h])
      return { vault, hosts, groups: [...byName].map(([name, hosts]) => ({ name, hosts })) }
    }),
  )
  loaded = $state(false)
  error = $state<string | null>(null)

  /** Hosts other hosts connect through (named in their ProxyJump). */
  gateways = $derived.by(() => {
    const names = new Set<string>()
    for (const h of this.list)
      for (const j of (h.proxyJump ?? '').split(',')) {
        // "user@bastion:2222" → "bastion"
        const n = j.trim().replace(/^[^@]*@/, '').replace(/:\d+$/, '')
        if (n) names.add(n.toLowerCase())
      }
    return new Set(this.list.filter((h) => [h.name, h.alias, h.hostname].some((n) => n && names.has(n.toLowerCase()))).map((h) => h.id))
  })

  groups = $derived.by<HostGroup[]>(() => {
    const byName = new Map<string, Host[]>()
    // Jump hosts come first, in their own group, as in the design.
    const jump = this.list.filter((h) => this.gateways.has(h.id))
    if (jump.length) byName.set(JUMP_GROUP, jump)
    for (const h of this.list) {
      if (this.gateways.has(h.id)) continue
      const key = h.group || NO_GROUP
      if (!byName.has(key)) byName.set(key, [])
      byName.get(key)!.push(h)
    }
    // Made with "New group" and still waiting for hosts.
    for (const name of prefs.value.emptyGroups ?? []) if (![...byName.keys()].some((k) => same(k, name))) byName.set(name, [])
    // Starred groups first; within each part, the order the user dragged them into
    // (groups not in it keep their place after those).
    const order = new Map((prefs.value.groupOrder ?? []).map((g, i) => [g, i]))
    const favs = new Set(prefs.value.favoriteGroups ?? [])
    return [...byName]
      .map(([name, hosts], i) => ({ name, hosts, fav: favs.has(name), rank: order.get(name) ?? order.size + i }))
      .sort((a, b) => Number(b.fav) - Number(a.fav) || a.rank - b.rank)
      .map(({ name, hosts }) => ({ name, hosts }))
  })

  /** Groups starred on Home (only ones that still exist). */
  favorites = $derived(new Set((prefs.value.favoriteGroups ?? []).filter((f) => this.groups.some((g) => g.name === f))))

  toggleFavorite(name: string) {
    const list = prefs.value.favoriteGroups ?? []
    prefs.setFavoriteGroups(list.includes(name) ? list.filter((f) => f !== name) : [...list, name])
  }

  /** Moves group name to position index among the groups and saves the order. */
  moveGroup(name: string, index: number) {
    const names = this.groups.map((g) => g.name).filter((g) => g !== name)
    names.splice(Math.max(0, Math.min(index, names.length)), 0, name)
    prefs.setGroupOrder(names)
  }

  groupNames = $derived([...new Set([...this.list.map((h) => h.group), ...(prefs.value.emptyGroups ?? [])].filter(Boolean))])

  /** The group's name as shown, when one exists (any case); NO_GROUP and the jump hosts group don't count. */
  findGroup(name: string): string | undefined {
    return this.groups.find((g) => g.name !== NO_GROUP && g.name !== JUMP_GROUP && same(g.name, name))?.name
  }

  /** Where a new group can go: the user's own hosts, or a vault they may change. */
  groupPlaces(ownHint: string) {
    const hint = 'Next you add its first host: the team sees the group once it has one.'
    return [{ id: '', name: 'My hosts', hint: ownHint }, ...this.writable.map((v) => ({ id: v.id, name: `${v.name} · ${v.teamName}`, hint }))]
  }

  /** Adds an empty group at the top (after the jump hosts) and returns its name; an existing one is returned as it is. */
  createGroup(name: string): string | undefined {
    name = name.trim()
    if (!name || same(name, NO_GROUP)) return undefined
    const existing = this.findGroup(name)
    if (existing) return existing
    prefs.setEmptyGroups([...(prefs.value.emptyGroups ?? []), name])
    const names = this.groups.map((g) => g.name).filter((g) => g !== name)
    names.splice(names[0] === JUMP_GROUP ? 1 : 0, 0, name)
    prefs.setGroupOrder(names)
    return name
  }

  /** Renames a group; a name that already exists merges the two. Its place in the list stays. */
  async renameGroup(from: string, to: string) {
    to = to.trim()
    if (same(to, NO_GROUP)) to = ''
    to = (to && this.findGroup(to)) || to
    if (!to || to === from) return
    // The order as shown now, so a new name doesn't move the group elsewhere.
    const names = this.groups.map((g) => g.name)
    const merge = names.includes(to)
    await this.regroup(from, to)
    prefs.setGroupOrder(names.flatMap((g) => (g === from ? (merge ? [] : [to]) : [g])))
    // A starred group stays starred under its new name (or makes the merged group starred).
    const favs = prefs.value.favoriteGroups ?? []
    if (favs.includes(from)) prefs.setFavoriteGroups([...new Set(favs.map((f) => (f === from ? to : f)))])
  }

  /** Deletes a group; its hosts stay, without a group. */
  async deleteGroup(name: string) {
    const names = this.groups.map((g) => g.name).filter((g) => g !== name)
    await this.regroup(name, '')
    prefs.setGroupOrder(names)
    const favs = prefs.value.favoriteGroups ?? []
    if (favs.includes(name)) prefs.setFavoriteGroups(favs.filter((f) => f !== name))
  }

  private async regroup(from: string, to: string) {
    const empty = prefs.value.emptyGroups ?? []
    const rest = empty.filter((g) => g !== from)
    // An empty group exists only in the settings; one with hosts is renamed on the hosts.
    const moved = this.list.some((h) => h.group === from)
    if (moved) {
      try {
        await HostService.RenameGroup(from, to)
        this.error = null
      } catch (e) {
        this.error = errorMessage(e)
        return
      }
    }
    prefs.setEmptyGroups(to && !moved && !this.groups.some((g) => g.name === to) ? [...rest, to] : rest)
    if (moved) await this.load()
  }

  async load() {
    try {
      this.list = (await HostService.List()) ?? []
      this.error = null
      // A "New group" that got hosts is an ordinary group now.
      const empty = prefs.value.emptyGroups ?? []
      const kept = empty.filter((g) => !this.list.some((h) => h.group && same(h.group, g)))
      if (kept.length !== empty.length) prefs.setEmptyGroups(kept)
    } catch (e) {
      this.error = errorMessage(e)
    }
    try {
      const [vaults, team] = await Promise.all([TeamHostService.Vaults(), TeamHostService.List()])
      this.vaults = vaults ?? []
      this.team = team ?? []
    } catch (e) {
      this.error ??= errorMessage(e)
    }
    this.loaded = true
  }

  vault(id: string): VaultInfo | undefined {
    return this.vaults.find((v) => v.id === id)
  }

  /** Whether the user may change what others see of this host, and delete it. */
  canEdit(h: Host): boolean {
    const t = asTeam(h)
    return !t || this.vault(t.vaultId)?.readOnly === false
  }

  /** Saves a host; throws a SaveError on failure. */
  async save(host: Host): Promise<Host> {
    try {
      const saved = await HostService.Save(host)
      await this.load()
      return saved
    } catch (e) {
      throw toSaveError(e)
    }
  }

  /** Moves a host into a group ("" for none), before host `before` (0: at the end). */
  async moveHost(id: number, group: string, before: number) {
    try {
      await HostService.MoveHost(id, group, before)
      this.error = null
    } catch (e) {
      this.error = errorMessage(e)
    }
    await this.load()
  }

  /**
   * Saves a team host: draft.user is the team's login name, ownUser the user's own. In a read-only vault only the
   * settings of this computer are saved. Throws a SaveError.
   */
  async saveTeam(draft: TeamHost): Promise<TeamHost> {
    try {
      const own = ownPart(draft)
      const saved = this.canEdit(draft) ? await TeamHostService.Save(draft.vaultId, draft.id, sharedPart(draft), own, draft.target) : await TeamHostService.SaveOwn(draft.id, own, draft.target)
      await this.load()
      return saved
    } catch (e) {
      void this.load()
      throw toSaveError(e)
    }
  }

  /** Saves the login user for a host; for a team host only on this computer. */
  async setUser(id: number, user: string) {
    if (isTeamId(id)) await TeamHostService.SetUser(id, user)
    else await HostService.SetUser(id, user)
    await this.load()
  }

  async remove(id: number) {
    if (isTeamId(id)) await TeamHostService.Delete(id)
    else await HostService.Delete(id)
    await this.load()
  }

  /** Deletes several hosts at once; returns how many were removed. */
  async removeMany(ids: number[]): Promise<number> {
    const n = await HostService.DeleteMany(ids)
    await this.load()
    return n
  }

  get(id: number) {
    return this.all.find((h) => h.id === id)
  }
}

export const hostStore = new HostStore()

/** What a vault holds of a team host. Go decides the same way (hosts.SharedHost); this only fills its fields. */
export function sharedPart(h: Host): SharedHost {
  const { domain, size, width, height, gateway, remoteApp } = h.rdp
  return {
    name: h.name, group: h.group, hostname: h.hostname, user: h.user, port: h.port, proxyJump: h.proxyJump, tags: h.tags, os: h.os, protocol: h.protocol,
    rdp: { domain, size, width, height, gatewayHost: gateway.host, gatewayPort: gateway.port, gatewayDomain: gateway.domain, remoteApp },
  }
}

/** What stays on this computer. */
export const ownPart = (h: TeamHost): Own => ({ user: h.ownUser, identityFile: h.identityFile, passwordRef: h.passwordRef, profile: h.profile, rdp: h.rdp })

/** Wails rejects with { message, cause } where cause is the marshalled Go error. */
function toSaveError(e: unknown): SaveError {
  const cause = (e as { cause?: { field?: string; message?: string } })?.cause
  if (cause?.field && cause.message) return { field: cause.field, message: cause.message }
  return { message: errorMessage(e) }
}

export function errorMessage(e: unknown): string {
  if (e && typeof e === 'object' && 'message' in e) return String((e as { message: unknown }).message)
  return String(e)
}

/** Reached with ssh: not a remote desktop or a serial console. */
export const overSSH = (h: { protocol: string }) => h.protocol !== 'rdp' && h.protocol !== 'serial'

/** The host asks for a login name before connecting. */
export const asksUser = (h: Host) => overSSH(h) && !h.user

/** The saved host a tab is connected to over ssh, or undefined (a serial console has no files or shared connection). */
export function sshHostId(s: Source | undefined): number | undefined {
  if (s?.kind !== 'host') return undefined
  const h = hostStore.get(s.hostId)
  return h && !overSSH(h) ? undefined : s.hostId
}

type Serial = NonNullable<Host['serial']>

/** Mirrors hosts.DefaultSerial. */
export const defaultSerial = (): Serial => ({ port: '', baud: 9600, dataBits: 8, parity: 'none', stopBits: 1, lineDelay: 50 })

/** "8N1" */
export const framing = (s: Serial) => `${s.dataBits}${(s.parity || 'none')[0].toUpperCase()}${s.stopBits}`

/** "user@hostname:port" for display. */
export function describe(h: Host): string {
  if (h.protocol === 'serial') {
    const s = h.serial ?? defaultSerial()
    return `${s.port || 'USB'} · ${s.baud} ${framing(s)}`
  }
  const host = h.hostname || h.alias
  const user = h.user ? `${h.user}@` : ''
  const port = h.port && h.port !== 22 ? `:${h.port}` : ''
  return `${user}${host}${port}`
}

export function initials(name: string): string {
  // IPv4 names all start alike ("10.50…"), so show the last octet instead.
  const ip = /^\d{1,3}(?:\.\d{1,3}){3}$/.exec(name)
  if (ip) return name.slice(name.lastIndexOf('.') + 1)
  // The first word names the service ("pg-primary" → PG, "haproxy-01" → HA).
  const first = name.split(/[-_.\s]+/).find(Boolean) ?? name
  return first.slice(0, 2).toUpperCase()
}

/** Badge tints; a host keeps its colour as long as its initials don't change. */
const tints = ['violet', 'amber', 'teal', 'lime', 'blue', 'rose'] as const
export type Tint = (typeof tints)[number]

export function tint(name: string): Tint {
  const key = initials(name)
  let h = 0
  for (const c of key) h = (h * 31 + c.charCodeAt(0)) >>> 0
  return tints[h % tints.length]
}
