<script lang="ts">
  import { Clipboard } from '@wailsio/runtime'
  import * as TeamService from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/teamservice'
  import { errorMessage, hostStore } from '../hosts.svelte'
  import { cloudSync, progressText, syncedAgo } from '../cloudsync.svelte'
  import { teams, type TeamInvite, type TeamView } from '../teams.svelte'
  import ConfirmDialog from './ConfirmDialog.svelte'
  import Icon from './Icon.svelte'
  import PromptDialog from './PromptDialog.svelte'
  import SafetyCode from './SafetyCode.svelte'
  import TeamActivity from './TeamActivity.svelte'
  import VaultShared from './VaultShared.svelte'

  // One team: its vaults, its members and the open invites. What a person may do is decided by the signed team log in
  // Go; the buttons here only follow it.
  let { team }: { team: TeamView } = $props()

  type Access = Record<string, number>
  type Member = NonNullable<TeamView['members']>[number]
  type Vault = NonNullable<TeamView['vaults']>[number]

  const id = $props.id()
  const field = 'h-9 rounded-[10px] border border-line bg-panel px-2.5 text-[13px] text-fg focus:border-accent focus:outline-none disabled:opacity-60'
  const small = 'h-9 rounded-[10px] border border-strong bg-panel px-3 text-[13px] font-semibold hover:bg-raised disabled:opacity-50'
  const cap = 'text-xs font-semibold tracking-wider text-subtle uppercase'
  const iconButton = 'grid size-8 place-items-center rounded-lg text-subtle hover:bg-hop hover:text-fg'

  const owner = $derived(team.role === 'owner')
  const admin = $derived(owner || team.role === 'admin')
  const vaults = $derived(team.vaults ?? [])
  const members = $derived(team.members ?? [])
  const alone = $derived(owner && members.length > 1 && members.filter((m) => m.role !== 'member').length < 2)
  const roles: Record<string, string> = { owner: 'Owner', admin: 'Admin', member: 'Member' }
  const kinds: Record<string, string> = { host: 'hosts', snippet: 'snippets', tunnel: 'tunnels' }

  const me = $derived(members.find((m) => m.me)?.account ?? '')
  /** The vault whose hosts are listed. */
  let listed = $state('')
  let activity = $state(false)
  const hostsIn = (vaultId: string) => hostStore.team.filter((h) => h.vaultId === vaultId).length

  let error = $state('')
  let prompt = $state<{ title: string; label: string; initial: string; hint?: string; submit: string; run: (v: string) => Promise<unknown> } | null>(null)
  let ask = $state<{ title: string; message: string; confirm: string; run: () => Promise<unknown> } | null>(null)

  async function run<T>(f: () => Promise<T>): Promise<{ value: T } | undefined> {
    const r = await teams.act(f)
    error = r ? '' : teams.error
    teams.error = ''
    return r
  }

  // --- invites
  let invites = $state<TeamInvite[]>([])
  let invitesError = $state('')
  let inviting = $state(false)
  let email = $state('')
  let role = $state('member')
  let access = $state<Access>({})
  let made = $state<{ email: string; code: string } | null>(null)
  let copied = $state(false)

  const teamId = $derived(team.id)
  const usable = $derived(admin && !team.error)

  async function loadInvites() {
    try {
      invites = (await TeamService.Invites(teamId)) ?? []
      invitesError = ''
    } catch (e) {
      invitesError = errorMessage(e)
    }
  }

  // The service has no way to tell this page that somebody used a code, so it looks now and then.
  $effect(() => {
    if (!usable) return
    void loadInvites()
    const t = setInterval(() => document.visibilityState === 'visible' && void loadInvites(), 30_000)
    return () => clearInterval(t)
  })

  function openInvite() {
    inviting = !inviting
    error = email = ''
    role = 'member'
    access = Object.fromEntries(vaults.map((v) => [v.id, 1]))
  }

  async function invite(e: SubmitEvent) {
    e.preventDefault()
    const to = email.trim()
    const r = await run(() => TeamService.Invite(team.id, to, role, role === 'member' ? $state.snapshot(access) : {}))
    if (!r) return
    made = { email: to, code: r.value }
    copied = inviting = false
    await loadInvites()
  }

  async function copyCode() {
    if (!made) return
    await Clipboard.SetText(made.code)
    copied = true
  }

  async function answer(f: () => Promise<unknown>) {
    await run(f)
    await loadInvites()
  }

  // --- members
  async function setAccess(m: Member, v: Vault, select: HTMLSelectElement) {
    const before = String(m.access?.[v.id] ?? 0)
    if (!(await run(() => TeamService.SetAccess(team.id, m.account, { [v.id]: Number(select.value) })))) select.value = before
  }

  const removable = (m: Member) => usable && !m.me && m.role !== 'owner' && (owner || m.role === 'member')

  function remove(m: Member) {
    ask = {
      title: `Remove ${m.email || 'this member'} from ${team.name}?`,
      message:
        "They lose access at once, and the team's hosts disappear from their computers at the next sync. They may still have what they saw or copied: change the server passwords and keys they knew. The vaults they could open get a new key.",
      confirm: 'Remove from the team',
      run: () => TeamService.Remove(team.id, m.account),
    }
  }

  function leave() {
    ask = {
      title: `Leave ${team.name}?`,
      message: "The team's hosts, snippets and tunnels are removed from your computers. Your own hosts stay. To come back you need a new invite.",
      confirm: 'Leave the team',
      run: () => TeamService.Leave(team.id),
    }
  }

  function deleteTeam() {
    ask = {
      title: `Delete ${team.name}?`,
      message: 'Every vault with its hosts, snippets and tunnels is deleted for everyone in the team, you too. Copy what you want to keep to your own hosts first. This can’t be undone.',
      confirm: 'Delete the team',
      run: () => TeamService.DeleteTeam(team.id),
    }
  }

  // --- handing the team over
  const offer = $derived(team.offer)
  const offeredTo = $derived(offer?.email || 'this admin')

  function acceptOffer() {
    ask = {
      title: `Become the owner of ${team.name}?`,
      message: 'You can then delete the team, hand it on, and add or remove admins. The team counts towards the limits of your account.',
      confirm: 'Accept',
      run: () => TeamService.AcceptOffer(team.id),
    }
  }

  function finishOffer(account: string) {
    ask = {
      title: `Hand ${team.name} over to ${offeredTo}?`,
      message: "They accepted an offer made on another of your computers. If you didn't make it, cancel it instead. After this they are the owner, and you stay as an admin.",
      confirm: 'Hand over the team',
      run: () => TeamService.FinishOffer(team.id, account),
    }
  }

  // --- a new key for a vault somebody lost access to
  let left = $state<{ id: string; name: string; count: number } | null>(null)

  async function changeKey(v: { id: string; name: string }, choice: '' | 'keep' | 'drop') {
    const r = await run(() => TeamService.ChangeKey(team.id, v.id, choice))
    if (r) left = r.value ? { id: v.id, name: v.name, count: r.value } : null
  }

  function setRole(m: Member, select: HTMLSelectElement) {
    const to = select.value
    select.value = m.role // until it is done
    const who = m.email || 'this member'
    if (to === 'owner')
      ask = {
        title: `Offer ${team.name} to ${who}?`,
        message:
          'They have 7 days to accept in their TuxShell. Then they become the owner: only they can delete the team, hand it on, and add or remove admins. You stay as an admin. Until they accept, you can take the offer back.',
        confirm: 'Send the offer',
        run: () => TeamService.Offer(team.id, m.account),
      }
    else if (to === 'admin')
      ask = {
        title: `Make ${who} an admin?`,
        message: 'Admins can open and change every vault, invite members and take away their access. Only you, the owner, can change admins.',
        confirm: 'Make admin',
        run: () => TeamService.SetRole(team.id, m.account, 'admin', {}),
      }
    else
      ask = {
        title: `Make ${who} a member?`,
        message: 'They can still connect to the hosts of every vault, but not change them. You can adjust each vault afterwards.',
        confirm: 'Make member',
        run: () => TeamService.SetRole(team.id, m.account, 'member', Object.fromEntries(vaults.map((v) => [v.id, 1]))),
      }
  }

  const accessNames = ['No access', 'Can connect', 'Can edit']
  const describeAccess = (a: TeamInvite['access']) =>
    vaults
      .filter((v) => a?.[v.id])
      .map((v) => `${v.name}: ${accessNames[a?.[v.id] ?? 0].toLowerCase()}`)
      .join(', ')
  const day = (unix: number) => new Date(unix * 1000).toLocaleDateString(undefined, { day: 'numeric', month: 'long' })
</script>

<article class="rounded-2xl border border-line bg-raised p-5" aria-labelledby="{id}-name">
  <header class="flex flex-wrap items-center gap-3">
    <span class="grid size-11 place-items-center rounded-2xl bg-accent/15 text-accent-text"><Icon name="users" size={22} /></span>
    <div class="min-w-0">
      <h3 id="{id}-name" class="truncate font-display text-lg font-bold">{team.name || 'Team'}</h3>
      {#if team.role}<p class="text-xs text-subtle">{members.length} {members.length === 1 ? 'person' : 'people'} · you're {team.role === 'owner' ? 'the owner' : team.role === 'admin' ? 'an admin' : 'a member'}</p>{/if}
    </div>
    {#if usable}
      <button
        class={iconButton}
        aria-label="Rename {team.name}"
        title="Rename the team"
        onclick={() => (prompt = { title: 'Rename team', label: 'Name', initial: team.name, submit: 'Rename', run: (v) => TeamService.Rename(team.id, v) })}
      >
        <Icon name="edit" size={15} />
      </button>
      <button class="{small} ml-auto" aria-expanded={inviting} onclick={openInvite}>Invite someone</button>
    {/if}
  </header>

  {#if team.error}
    <p role="alert" class="mt-4 rounded-xl border border-warning/40 bg-warning/10 px-3.5 py-2.5 text-sm text-warning">{team.error}</p>
    {#if team.missing}
      <p class="mt-3 text-sm text-muted">Its hosts stay here until you remove them. If the service lists the team again, they come back.</p>
      {#if error}<p role="alert" class="mt-2 text-sm text-warning">{error}</p>{/if}
      <button class="{small} mt-3" disabled={teams.busy} onclick={() => run(() => TeamService.Forget(team.id))}>Remove from this computer</button>
    {/if}
  {:else}
    {#if error}<p role="alert" class="mt-4 text-sm text-warning">{error}</p>{/if}

    {#if offer}
      <div class="mt-4 rounded-xl border border-accent/50 bg-accent/10 p-4" role="status">
        {#if offer.toMe}
          {#if offer.accepted}
            <p class="text-sm font-semibold">You agreed to become the owner of {team.name}</p>
            <p class="mt-0.5 text-xs text-muted">It happens when the owner's TuxShell syncs next. Until then you can change your mind.</p>
          {:else}
            <p class="text-sm font-semibold">The owner wants to hand {team.name} over to you</p>
            <p class="mt-0.5 text-xs text-muted">You would be the only one who can delete the team and add or remove admins. The offer ends on {day(offer.expires)}.</p>
          {/if}
        {:else if offer.accepted}
          <p class="text-sm font-semibold">{offeredTo} agreed to become the owner</p>
          <p class="mt-0.5 text-xs text-muted">
            {offer.here ? 'This computer hands the team over at its next sync.' : 'The offer was made on another of your computers. That one finishes it when it syncs, or you can do it here.'}
          </p>
        {:else}
          <p class="text-sm font-semibold">Waiting for {offeredTo} to accept the team</p>
          <p class="mt-0.5 text-xs text-muted">You stay the owner until they do. The offer ends on {day(offer.expires)}.</p>
        {/if}
        <div class="mt-2.5 flex flex-wrap gap-2">
          {#if offer.toMe && !offer.accepted}
            <button class="h-9 rounded-[10px] bg-accent px-3.5 text-[13px] font-bold text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={teams.busy} onclick={acceptOffer}>Accept…</button>
          {:else if !offer.toMe && offer.accepted && !offer.here}
            <button class="h-9 rounded-[10px] bg-accent px-3.5 text-[13px] font-bold text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={teams.busy} onclick={() => finishOffer(offer.account)}>Hand over…</button>
          {/if}
          <button class={small} disabled={teams.busy} onclick={() => run(() => TeamService.DropOffer(team.id))}>{offer.toMe ? 'Decline' : 'Cancel the offer'}</button>
        </div>
      </div>
    {/if}

    {#if inviting}
      <form class="mt-4 grid gap-3.5 rounded-xl border border-line bg-ground p-4" aria-label="Invite someone to {team.name}" onsubmit={invite}>
        <div class="grid gap-3.5 sm:grid-cols-[1fr_auto]">
          <label class="grid gap-1.5 text-xs font-medium text-muted"
            >Email of their TuxShell account
            <input class={field} type="email" required autocomplete="off" bind:value={email} />
          </label>
          <label class="grid gap-1.5 text-xs font-medium text-muted"
            >Role
            <select class={field} disabled={!owner} title={owner ? undefined : 'Only the owner can invite admins'} bind:value={role}>
              <option value="member">Member</option>
              <option value="admin">Admin</option>
            </select>
          </label>
        </div>
        {#if role === 'admin'}
          <p class="text-xs text-subtle">Admins can open and change every vault, and invite members.</p>
        {:else}
          <div class="flex flex-wrap gap-3">
            {#each vaults as v (v.id)}
              <label class="grid gap-1.5 text-xs font-medium text-muted"
                >{v.name}
                <select class={field} bind:value={access[v.id]}>
                  {#each accessNames as n, i (n)}<option value={i}>{n}</option>{/each}
                </select>
              </label>
            {/each}
          </div>
        {/if}
        <div class="flex items-center gap-2.5">
          <button type="submit" class="h-9 rounded-[10px] bg-accent px-3.5 text-[13px] font-bold text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={teams.busy}>{teams.busy ? 'Working…' : 'Make an invite code'}</button>
          <button type="button" class={small} onclick={() => (inviting = false)}>Cancel</button>
        </div>
      </form>
    {/if}

    {#if made}
      <div class="mt-4 rounded-xl border border-accent/50 bg-accent/10 p-4" role="status">
        <p class="text-sm font-semibold">Send this code to {made.email}</p>
        <p class="mt-0.5 text-xs text-muted">Use a chat or call you trust; TuxShell sends no email. It's shown only now and works for 7 days, once. After they join, you approve them here.</p>
        <p class="mt-2.5 rounded-lg border border-line bg-panel px-3 py-2 font-mono text-xs break-all select-text">{made.code}</p>
        <div class="mt-2.5 flex gap-2">
          <button class={small} onclick={copyCode}>{copied ? 'Copied' : 'Copy code'}</button>
          <button class={small} onclick={() => (made = null)}>Done</button>
        </div>
      </div>
    {/if}

    {#each vaults.filter((v) => v.deleteKind) as v (v.id)}
      <div role="alert" class="mt-4 rounded-xl border border-warning/50 bg-warning/10 p-4">
        <p class="text-sm font-semibold">{v.deleteCount} {kinds[v.deleteKind] ?? 'records'} of {v.name} were deleted on this computer</p>
        <p class="mt-0.5 text-xs text-muted">Sync stopped before deleting them for the whole team. If you didn't mean to, bring them back.</p>
        <div class="mt-2.5 flex gap-2">
          <button class={small} disabled={teams.busy} onclick={() => run(() => TeamService.RestoreDeleted(v.id))}>Bring them back</button>
          <button class="{small} text-danger-text" disabled={teams.busy} onclick={() => run(() => TeamService.ConfirmDeletions(v.id))}>Delete for the team</button>
        </div>
      </div>
    {/each}

    {#if left}
      {@const l = left}
      <div role="alert" class="mt-4 rounded-xl border border-warning/50 bg-warning/10 p-4">
        <p class="text-sm font-semibold">
          {l.count === 1 ? 'One record' : `${l.count} records`} in {l.name} {l.count === 1 ? 'was' : 'were'} last changed by someone who lost access, or {l.count === 1 ? 'is' : 'are'} damaged
        </p>
        <p class="mt-0.5 text-xs text-muted">
          This computer didn't see the {l.count === 1 ? 'change' : 'changes'} while they still had access, so TuxShell can't tell whether {l.count === 1 ? 'it was' : 'they were'} made before or after. Keep
          {l.count === 1 ? 'it' : 'them'} if you expected changes from them; otherwise go back to what this computer has. New hosts from them are then deleted. Damaged records can't be kept.
        </p>
        <div class="mt-2.5 flex flex-wrap gap-2">
          <button class={small} disabled={teams.busy} onclick={() => changeKey(l, 'drop')}>Go back to this computer's version</button>
          <button class={small} disabled={teams.busy} onclick={() => changeKey(l, 'keep')}>Keep their changes</button>
          <button class={small} onclick={() => (left = null)}>Not now</button>
        </div>
      </div>
    {/if}

    {#each invites.filter((i) => i.asked) as i (i.id)}
      <div class="mt-4 rounded-xl border border-accent/50 bg-accent/10 p-4">
        <p class="text-sm font-semibold">{i.email} wants to join</p>
        {#if i.problem}
          <p role="alert" class="mt-1 text-xs text-warning">{i.problem}</p>
        {:else if i.mine}
          <p class="mt-0.5 text-xs text-muted">
            Call them, or meet them, and ask them to read their code. Approve only if it's exactly this one: that proves nobody took their place on the way.
          </p>
          <SafetyCode code={i.safetyCode} />
          <p class="mt-2 text-xs text-subtle">They'll be {i.role === 'admin' ? 'an admin' : `a member${describeAccess(i.access) ? ` (${describeAccess(i.access)})` : ' without access to any vault yet'}`}.</p>
        {:else}
          <p class="mt-0.5 text-xs text-muted">{i.invitedBy || 'The admin who invited them'} has to approve this one.</p>
        {/if}
        <div class="mt-3 flex gap-2">
          {#if i.mine && !i.problem}
            <button class="h-9 rounded-[10px] bg-accent px-3.5 text-[13px] font-bold text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={teams.busy} onclick={() => answer(() => TeamService.Approve(team.id, i.id, i.safetyCode))}>The codes match, let them in</button>
          {/if}
          <button class="{small} text-danger-text" disabled={teams.busy} onclick={() => answer(() => TeamService.CancelInvite(team.id, i.id))}>Refuse</button>
        </div>
      </div>
    {/each}

    <div class="mt-5 flex items-center gap-2">
      <h4 class={cap}>Vaults</h4>
      {#if usable}
        <button
          class={iconButton}
          aria-label="New vault in {team.name}"
          title="New vault"
          onclick={() => (prompt = { title: 'New vault', label: 'Name', initial: '', hint: 'Only admins can open it until you give members access.', submit: 'Create', run: (v) => TeamService.CreateVault(team.id, v) })}
        >
          <Icon name="plus" size={14} />
        </button>
      {/if}
    </div>
    <ul class="mt-1.5 divide-y divide-line rounded-xl border border-line bg-panel">
      {#each vaults as v (v.id)}
        <li class="flex flex-wrap items-center gap-x-3 gap-y-1 px-3.5 py-2.5">
          <span class="text-subtle"><Icon name={v.access > 1 ? 'folder' : 'lock'} size={15} /></span>
          <button
            class="-mx-1.5 flex min-w-0 items-center gap-2 rounded-md px-1.5 py-0.5 hover:bg-raised"
            aria-expanded={listed === v.id}
            aria-controls="{id}-hosts-{v.id}"
            title="See the hosts in {v.name} and who shared them"
            onclick={() => (listed = listed === v.id ? '' : v.id)}
          >
            <span class="truncate text-sm font-semibold">{v.name}</span>
            <span class="shrink-0 rounded-full bg-hop px-2 py-0.5 text-[11px] font-semibold text-muted">{hostsIn(v.id)} {hostsIn(v.id) === 1 ? 'host' : 'hosts'}</span>
            <span class="shrink-0 text-subtle transition-transform {listed === v.id ? 'rotate-90' : ''}"><Icon name="chevron" size={11} /></span>
          </button>
          <span class="text-xs {v.lastError ? 'text-warning' : 'text-subtle'}">{cloudSync.progress?.vaultId === v.id ? progressText(cloudSync.progress) : v.lastError || (v.lastSync ? `synced ${syncedAgo(v.lastSync, Date.now())}` : 'not synced yet')}</span>
          {#if v.needsNewKey}<span class="rounded-full border border-warning/50 px-2 py-0.5 text-[11px] font-semibold text-warning" title="Someone lost access to this vault since its key was made">Key change needed</span>
            {#if usable}<button class="{small} h-7 px-2.5 text-xs" disabled={teams.busy} onclick={() => changeKey(v, '')}>{teams.busy ? 'Working…' : 'Change key'}</button>{/if}{/if}
          <span class="ml-auto text-xs text-subtle">{accessNames[v.access]}</span>
          {#if usable}
            <button class={iconButton} aria-label="Rename {v.name}" title="Rename" onclick={() => (prompt = { title: 'Rename vault', label: 'Name', initial: v.name, submit: 'Rename', run: (n) => TeamService.RenameVault(team.id, v.id, n) })}><Icon name="edit" size={14} /></button>
            <button
              class={iconButton}
              aria-label="Delete {v.name}"
              title="Delete"
              onclick={() =>
                (ask = {
                  title: `Delete ${v.name}?`,
                  message: 'Its hosts, snippets and tunnels are deleted for everyone in the team, on all their computers. This can’t be undone.',
                  confirm: 'Delete for the team',
                  run: () => TeamService.DeleteVault(team.id, v.id),
                })}><Icon name="trash" size={14} /></button
            >
          {/if}
          {#if listed === v.id}<VaultShared id="{id}-hosts-{v.id}" vaultId={v.id} name={v.name} {me} />{/if}
        </li>
      {:else}
        <li class="px-3.5 py-2.5 text-sm text-subtle">{admin ? 'No vaults. Make one to share hosts.' : 'You have no access to a vault yet. Ask an admin.'}</li>
      {/each}
    </ul>

    <h4 class="{cap} mt-5">Members</h4>
    <ul class="mt-1.5 divide-y divide-line rounded-xl border border-line bg-panel">
      {#each members as m (m.account)}
        <li class="flex flex-wrap items-center gap-x-3 gap-y-2 px-3.5 py-2.5">
          <span class="grid size-8 shrink-0 place-items-center rounded-full bg-accent-chip text-xs font-bold text-accent-ink uppercase" aria-hidden="true">{m.email.charAt(0) || '?'}</span>
          <span class="min-w-0 flex-1 truncate text-sm">
            {#if m.email}{m.email}{:else}<span class="text-warning">Email not confirmed by the team's log</span>{/if}{#if m.me}<span class="ml-1.5 text-subtle">(you)</span>{/if}
          </span>
          {#if m.role === 'member'}
            {#each vaults as v (v.id)}
              <label class="flex items-center gap-1.5 text-xs text-muted"
                >{v.name}
                {#if usable}
                  <select class={field} disabled={teams.busy} value={String(m.access?.[v.id] ?? 0)} onchange={(e) => setAccess(m, v, e.currentTarget)}>
                    {#each accessNames as n, i (n)}<option value={String(i)}>{n}</option>{/each}
                  </select>
                {:else}<span class="text-subtle">{accessNames[m.access?.[v.id] ?? 0]}</span>{/if}
              </label>
            {/each}
          {:else}<span class="text-xs text-subtle">Every vault</span>{/if}
          {#if owner && !m.me}
            <select class={field} aria-label="Role of {m.email}" disabled={teams.busy} value={m.role} onchange={(e) => setRole(m, e.currentTarget)}>
              <option value="member">Member</option>
              <option value="admin">Admin</option>
              {#if m.role === 'admin'}<option value="owner">Owner…</option>{/if}
            </select>
          {:else}<span class="w-16 text-right text-xs font-semibold text-muted">{roles[m.role] ?? m.role}</span>{/if}
          {#if removable(m)}
            <button class={iconButton} aria-label="Remove {m.email || 'this member'} from the team" title="Remove from the team" disabled={teams.busy} onclick={() => remove(m)}><Icon name="x" size={14} /></button>
          {/if}
        </li>
      {/each}
      {#each invites.filter((i) => !i.asked) as i (i.id)}
        <li class="flex flex-wrap items-center gap-x-3 gap-y-2 px-3.5 py-2.5">
          <span class="grid size-8 shrink-0 place-items-center rounded-full border border-dashed border-strong text-xs font-bold text-subtle uppercase" aria-hidden="true">{i.email.charAt(0) || '?'}</span>
          <span class="min-w-0 flex-1 truncate text-sm text-muted">{i.email}</span>
          <span class="text-xs {i.problem ? 'text-warning' : 'text-subtle'}">{i.problem || `invited · until ${day(i.expires)}`}</span>
          <button class={iconButton} aria-label="Cancel the invite for {i.email}" title="Cancel invite" disabled={teams.busy} onclick={() => answer(() => TeamService.CancelInvite(team.id, i.id))}><Icon name="x" size={14} /></button>
        </li>
      {/each}
    </ul>
    {#if invitesError}<p role="alert" class="mt-2 text-xs text-warning">Couldn't look for people waiting to join: {invitesError}</p>{/if}
    {#if alone}
      <p class="mt-3 text-xs text-subtle">
        Only you can manage this team. Make someone you trust an admin too: if you lose your password or Secret Key, nobody can reset them, and the team would be left without an admin.
      </p>
    {/if}

    <h4 class="{cap} mt-5">
      <button class="-mx-1.5 flex items-center gap-2 rounded-md px-1.5 py-0.5 tracking-wider uppercase hover:text-fg" aria-expanded={activity} aria-controls="{id}-activity" onclick={() => (activity = !activity)}>
        Activity<span class="transition-transform {activity ? 'rotate-90' : ''}"><Icon name="chevron" size={11} /></span>
      </button>
    </h4>
    {#if activity}<TeamActivity id="{id}-activity" teamId={team.id} name={team.name} />{/if}

    <footer class="mt-5 flex flex-wrap items-center gap-3 border-t border-line pt-4">
      {#if owner}
        <p class="min-w-0 flex-1 text-xs text-subtle">
          {members.length > 1 ? 'To leave, hand the team over first: make someone an admin, then choose Owner as their role.' : 'You are the only one in this team.'}
        </p>
        <button class="{small} text-danger-text" disabled={teams.busy} onclick={deleteTeam}>Delete team…</button>
      {:else}
        <button class="{small} ml-auto text-danger-text" disabled={teams.busy} onclick={leave}>Leave team…</button>
      {/if}
    </footer>
  {/if}
</article>

{#if prompt}
  {@const p = prompt}
  <PromptDialog title={p.title} label={p.label} initial={p.initial} hint={p.hint} submitLabel={p.submit} onSubmit={(v) => void run(() => p.run(v))} onClose={() => (prompt = null)} />
{/if}
{#if ask}
  {@const a = ask}
  <ConfirmDialog
    title={a.title}
    message={a.message}
    confirmLabel={a.confirm}
    onConfirm={async () => {
      if (!(await run(a.run))) throw new Error(error)
    }}
    onClose={() => (ask = null)}
  />
{/if}
