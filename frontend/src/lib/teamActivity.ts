import type { ActivityView } from '../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/models'

// The words for a team's activity. Go sends what happened; who may see what is decided there.

export type Activity = Omit<ActivityView, 'fields'> & { fields: string[] | null }

const FIELDS: Record<string, string> = {
  name: 'name',
  group: 'group',
  hostname: 'address',
  user: 'user',
  port: 'port',
  proxyJump: 'jump host',
  tags: 'tags',
  os: 'OS',
  protocol: 'type',
  rdp: 'remote desktop options',
  body: 'text',
  command: 'command',
  host: 'host',
  kind: 'type',
  bindPort: 'local port',
  targetHost: 'target',
  targetPort: 'target port',
}

const ROLES: Record<string, string> = { owner: 'the owner', admin: 'an admin', member: 'a member' }

function and(list: string[]): string {
  return list.length < 2 ? (list[0] ?? '') : `${list.slice(0, -1).join(', ')} and ${list[list.length - 1]}`
}

/** What changed: "address and port". Without the name, which the sentence says itself. */
function changed(a: Activity): string {
  const known = (a.fields ?? []).filter((f) => f !== 'name' || !a.old)
  return and([...new Set(known.map((f) => FIELDS[f] ?? 'other settings'))])
}

/** Whether a line is about a shared record, not about the team itself. */
export const aboutRecord = (a: Activity) => a.kind !== ''

/** What someone did, to follow their name: "added the host web to Servers". */
export function sentence(a: Activity): string {
  const vault = a.vault || 'a vault'
  if (aboutRecord(a)) {
    const what = a.count ? `${a.count} ${a.kind}s` : `the ${a.kind} ${a.name || '(name not known)'}`
    if (a.do === 'add') return `added ${what} to ${vault}`
    if (a.do === 'delete') return `deleted ${what} from ${vault}`
    if (a.do !== 'change') return `did something to ${what} in ${vault}`
    const fields = changed(a)
    if (a.old) return `renamed the ${a.kind} ${a.old} to ${a.name}${fields ? ` and changed its ${fields}` : ''} in ${vault}`
    return fields ? `changed the ${fields} of ${what} in ${vault}` : `changed ${what} in ${vault}`
  }
  const member = a.member || 'someone'
  switch (a.do) {
    case 'create':
      return `made the team ${a.name}`
    case 'rename':
      return `renamed the team to ${a.name}`
    case 'add member':
      return `let ${member} in as ${ROLES[a.role] ?? a.role}`
    case 'set role':
      return `made ${member} ${ROLES[a.role] ?? a.role}`
    case 'set access':
      return `changed what ${member} can open`
    case 'remove member':
      return `removed ${member} from the team`
    case 'leave':
      return 'left the team'
    case 'transfer owner':
      return `made ${member} the owner`
    case 'delete':
      return 'deleted the team'
    case 'create vault':
      return a.vault ? `made the vault ${a.vault}` : 'made a vault that is gone now'
    case 'rename vault':
      return a.vault ? `renamed a vault, now ${a.vault}` : 'renamed a vault that is gone now'
    case 'delete vault':
      return 'deleted a vault'
    case 'rotate key':
      return `changed the key of ${vault}`
    default:
      return 'changed the team'
  }
}

/** Lines grouped by day, in the order given. */
export function byDay(list: Activity[], day: (unix: number) => string): { day: string; lines: Activity[] }[] {
  const out: { day: string; lines: Activity[] }[] = []
  for (const a of list) {
    const d = day(a.at)
    if (out[out.length - 1]?.day === d) out[out.length - 1].lines.push(a)
    else out.push({ day: d, lines: [a] })
  }
  return out
}
