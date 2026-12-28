import { describe, expect, it, vi } from 'vitest'

// No window or backend here: only the stores themselves.
vi.mock('@wailsio/runtime', () => ({ Events: { On: () => () => {} }, Call: { ByID: async () => null } }))
vi.mock('./settings.svelte', () => ({ prefs: { value: {} } }))
vi.mock('./workspace.svelte', () => ({ workspace: {} }))
vi.mock('./layouts.svelte', () => ({ layouts: {} }))

const { asTeam, emptyHost, emptyTeamHost, isTeamId, ownPart, sharedPart } = await import('./hosts.svelte')
const { changeOf, changedHosts } = await import('./teams.svelte')

const change = { hostId: 2 ** 40 + 1, name: 'db', before: 'a@10.0.0.1:22', target: 'a@10.0.0.2:22', changedBy: 'acc' }

describe('team hosts', () => {
  it('tells team hosts from own ones', () => {
    expect(asTeam(emptyHost())).toBeUndefined()
    expect(asTeam(undefined)).toBeUndefined()
    expect(asTeam(emptyTeamHost('v1'))?.vaultId).toBe('v1')
    expect(isTeamId(7)).toBe(false)
    expect(isTeamId(2 ** 40 + 1)).toBe(true)
  })

  it('never puts personal settings in the shared part', () => {
    const h = {
      ...emptyTeamHost('v1'),
      name: 'db', hostname: '10.0.0.1', user: 'team', ownUser: 'own-login', identityFile: '/home/own-key', passwordRef: 'op://own-vault/item/field', profile: 'own-profile', rdpCert: 'own-cert',
    }
    h.rdp.folders = [{ name: 'own-folder', path: '/home/own' }]
    h.rdp.gateway = { host: 'gw', port: 443, user: 'own-gateway-user', domain: 'corp' }
    expect(JSON.stringify(sharedPart(h))).not.toContain('own')
    expect(sharedPart(h)).toMatchObject({ user: 'team', rdp: { gatewayHost: 'gw', gatewayDomain: 'corp' } })
    expect(ownPart(h)).toMatchObject({ user: 'own-login', identityFile: '/home/own-key', profile: 'own-profile' })
  })
})

describe('changed hosts', () => {
  const refused = Object.assign(new Error('changed'), { cause: change })

  it('finds the change in an error from Go', () => {
    expect(changeOf(refused)).toEqual(change)
    expect(changeOf(new Error('other'))).toBeUndefined()
    expect(changeOf({ cause: { field: 'hostname', message: 'x' } })).toBeUndefined()
    expect(changeOf(null)).toBeUndefined()
  })

  it('asks once for several panes, and does not retry after a no', async () => {
    const f = vi.fn(async () => {
      throw refused
    })
    const both = Promise.allSettled([changedHosts.around(f), changedHosts.around(f)])
    await vi.waitFor(() => expect(changedHosts.queue).toHaveLength(1))
    changedHosts.close(changedHosts.queue[0])
    expect((await both).map((r) => r.status)).toEqual(['rejected', 'rejected'])
    expect(f).toHaveBeenCalledTimes(2)
    expect(changedHosts.queue).toHaveLength(0)
  })

  it('runs again once after a yes', async () => {
    let approved = false
    const f = vi.fn(async () => {
      if (!approved) throw refused
      return 'session'
    })
    const p = changedHosts.around(f)
    await vi.waitFor(() => expect(changedHosts.queue).toHaveLength(1))
    approved = true
    changedHosts.close(changedHosts.queue[0], true)
    expect(await p).toBe('session')
    expect(f).toHaveBeenCalledTimes(2)
  })
})

describe('hosts from teammates', () => {
  it('counts new ones until they were shown, and keeps them marked', async () => {
    const { hostStore } = await import('./hosts.svelte')
    const { arrivals } = await import('./teams.svelte')
    const host = (id: number, fresh: boolean) => ({ ...emptyTeamHost('v1'), id: 2 ** 40 + id, name: `h${id}`, new: fresh })
    hostStore.vaults = [{ id: 'v1', name: 'Servers', teamId: 't', teamName: 'Ops', readOnly: false }]
    hostStore.team = [host(1, true), host(2, false)]
    expect(arrivals.count('v1')).toBe(1)
    await arrivals.seen('v1')
    expect(arrivals.count('v1')).toBe(0)
    expect(hostStore.team.map((h) => arrivals.marked(h))).toEqual([true, false])
  })
})
