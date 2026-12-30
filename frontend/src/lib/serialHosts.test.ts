import { describe as group, expect, it, vi } from 'vitest'

vi.mock('../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/service', () => ({}))
vi.mock('../../bindings/github.com/vgrigolaia/tuxshell/internal/hosts/teamhostservice', () => ({}))
vi.mock('./settings.svelte', () => ({ prefs: { value: {} } }))
import { asksUser, defaultSerial, describe, hostStore, sshHostId, type Host } from './hosts.svelte'

const host = (h: Partial<Host>) => ({ id: 1, name: 'x', hostname: '', alias: '', user: '', port: 22, protocol: 'ssh', ...h }) as Host

group('serial consoles', () => {
  it('are shown with their port and settings', () => {
    expect(describe(host({ protocol: 'serial' }))).toBe('USB · 9600 8N1')
    expect(describe(host({ protocol: 'serial', serial: { ...defaultSerial(), port: 'COM3', baud: 115200, parity: 'even' } }))).toBe('COM3 · 115200 8E1')
  })
  it('never ask for a login name', () => {
    expect(asksUser(host({ protocol: 'serial' }))).toBe(false)
    expect(asksUser(host({}))).toBe(true)
    expect(asksUser(host({ user: 'me' }))).toBe(false)
  })
  it('have no ssh connection for Files', () => {
    vi.spyOn(hostStore, 'get').mockImplementation((id) => host({ id, protocol: id === 1 ? 'serial' : 'ssh' }))
    expect(sshHostId({ kind: 'host', hostId: 1 })).toBeUndefined()
    expect(sshHostId({ kind: 'host', hostId: 2 })).toBe(2)
    expect(sshHostId({ kind: 'shell' })).toBeUndefined()
  })
})
