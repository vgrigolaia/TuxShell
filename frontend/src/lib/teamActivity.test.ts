import { describe, expect, it } from 'vitest'
import { byDay, sentence, type Activity } from './teamActivity'

const a = (x: Partial<Activity>): Activity => ({
  at: 0, who: '', me: false, do: '', kind: '', name: '', old: '', fields: [], count: 0, vault: '', member: '', role: '', ...x,
})

describe('sentence', () => {
  it('tells what happened to a record', () => {
    const web = { kind: 'host', name: 'web', vault: 'Servers' }
    expect(sentence(a({ ...web, do: 'add' }))).toBe('added the host web to Servers')
    expect(sentence(a({ ...web, do: 'delete' }))).toBe('deleted the host web from Servers')
    expect(sentence(a({ ...web, do: 'change', fields: ['hostname', 'port', 'user'] }))).toBe('changed the address, port and user of the host web in Servers')
    expect(sentence(a({ ...web, do: 'change', fields: null }))).toBe('changed the host web in Servers')
    expect(sentence(a({ ...web, do: 'change', old: 'www', fields: ['name'] }))).toBe('renamed the host www to web in Servers')
    expect(sentence(a({ ...web, do: 'change', old: 'www', fields: ['name', 'port'] }))).toBe('renamed the host www to web and changed its port in Servers')
    expect(sentence(a({ kind: 'host', do: 'add', count: 60, vault: 'Servers' }))).toBe('added 60 hosts to Servers')
  })
  it('names fields and actions of a newer TuxShell plainly', () => {
    expect(sentence(a({ kind: 'host', name: 'web', vault: 'V', do: 'change', fields: ['x', 'y'] }))).toBe('changed the other settings of the host web in V')
    expect(sentence(a({ do: 'something new' }))).toBe('changed the team')
  })
  it('tells what happened to the team', () => {
    expect(sentence(a({ do: 'add member', member: 'b@example.com', role: 'admin' }))).toBe('let b@example.com in as an admin')
    expect(sentence(a({ do: 'remove member' }))).toBe('removed someone from the team')
    expect(sentence(a({ do: 'create vault' }))).toBe('made a vault that is gone now')
  })
})

describe('byDay', () => {
  it('keeps the order', () => {
    const list = [a({ at: 30 }), a({ at: 21 }), a({ at: 10 })]
    expect(byDay(list, (t) => String(Math.floor(t / 20))).map((d) => [d.day, d.lines.length])).toEqual([['1', 2], ['0', 1]])
  })
})
