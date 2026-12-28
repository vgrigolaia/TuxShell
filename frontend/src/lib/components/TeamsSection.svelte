<script lang="ts">
  import * as TeamService from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/teamservice'
  import { cloudSync } from '../cloudsync.svelte'
  import { teams } from '../teams.svelte'
  import Icon from './Icon.svelte'
  import SafetyCode from './SafetyCode.svelte'
  import TeamCard from './TeamCard.svelte'

  // Home → Sync & Teams, for a signed-in account: the teams, joining one, and making one.
  const id = $props.id()
  const field = 'h-10 w-full rounded-xl border border-line bg-panel px-3 text-sm text-fg focus:border-accent focus:outline-none'
  const primary = 'h-[42px] rounded-[13px] bg-accent px-[18px] text-sm font-bold text-on-accent hover:bg-accent/90 disabled:opacity-50'
  const plain = 'h-[42px] rounded-[13px] border border-strong bg-panel px-4 text-sm font-semibold hover:bg-raised disabled:opacity-50'
  const card = 'rounded-2xl border border-line bg-raised p-5'

  let form = $state<'create' | 'join' | null>(null)
  let name = $state('')
  let vault = $state('Servers')
  let founder = $state('') // the address the team sees; '' is the account's own
  let code = $state('')
  let error = $state('')

  const list = $derived(teams.view.teams ?? [])
  const waiting = $derived(teams.view.waiting ?? [])
  const gone = $derived(teams.view.gone ?? [])
  const unconfirmed = $derived(teams.view.unconfirmed ?? [])

  function open(f: 'create' | 'join' | null) {
    form = f
    error = ''
    code = ''
    founder = ''
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault()
    error = ''
    const done = form === 'create' ? await teams.act(() => TeamService.Create(name, vault, founder)) : await teams.act(() => TeamService.Join(code.trim()))
    if (done) {
      name = ''
      open(null)
    } else {
      error = teams.error
      teams.error = ''
    }
  }

  const day = (unix: number) => new Date(unix * 1000).toLocaleDateString(undefined, { day: 'numeric', month: 'long' })
</script>

<section class="flex flex-col gap-4" aria-labelledby="{id}-title">
  <div class="mt-2 flex flex-wrap items-center gap-3">
    <h2 id="{id}-title" class="font-display text-xl font-bold">Teams</h2>
    <div class="ml-auto flex gap-2.5">
      <button class={plain} aria-expanded={form === 'join'} onclick={() => open(form === 'join' ? null : 'join')}>Join with a code</button>
      <button class={list.length ? plain : primary} aria-expanded={form === 'create'} onclick={() => open(form === 'create' ? null : 'create')}>Create a team</button>
    </div>
  </div>

  {#if form}
    <form class="{card} grid max-w-xl gap-3.5" aria-labelledby="{id}-form" onsubmit={submit}>
      <h3 id="{id}-form" class="text-[15px] font-bold">{form === 'create' ? 'Create a team' : 'Join a team'}</h3>
      {#if form === 'create'}
        <label class="grid gap-1.5 text-xs font-medium text-muted"
          >Team name
          <input class={field} required maxlength="60" placeholder="Infrastructure" autocomplete="off" bind:value={name} />
          <span class="font-normal text-subtle">The sync service can read the team name, so it can show it to people you invite.</span>
        </label>
        <label class="grid gap-1.5 text-xs font-medium text-muted"
          >First vault
          <input class={field} required maxlength="60" autocomplete="off" bind:value={vault} />
          <span class="font-normal text-subtle">A vault holds shared hosts, snippets and tunnels. You choose who opens each one; its name and contents are encrypted.</span>
        </label>
        {#if cloudSync.emails.emails?.length}
          <label class="grid gap-1.5 text-xs font-medium text-muted"
            >Your address in this team
            <select class={field} bind:value={founder}>
              <option value="">{cloudSync.status.email}</option>
              {#each cloudSync.emails.emails as e (e)}<option value={e}>{e}</option>{/each}
            </select>
            <span class="font-normal text-subtle">The people in the team see only this one.</span>
          </label>
        {/if}
      {:else}
        <label class="grid gap-1.5 text-xs font-medium text-muted"
          >Invite code
          <input class="{field} font-mono" required autocomplete="off" spellcheck="false" bind:value={code} />
          <span class="font-normal text-subtle">The person who invited you sends it. They approve you after you compare a short code with each other.</span>
        </label>
      {/if}
      {#if error}<p role="alert" class="text-sm text-warning">{error}</p>{/if}
      <div class="flex gap-2.5">
        <button type="submit" class={primary} disabled={teams.busy}>{teams.busy ? 'Working…' : form === 'create' ? 'Create team' : 'Ask to join'}</button>
        <button type="button" class={plain} onclick={() => open(null)}>Cancel</button>
      </div>
    </form>
  {/if}

  {#if teams.view.error}<p role="alert" class="text-sm text-warning">{teams.view.error}</p>{/if}

  {#if gone.length}
    <div role="status" class="{card} flex flex-wrap items-center gap-3">
      <p class="min-w-0 flex-1 text-sm">
        You're no longer in {gone.join(', ')}. The shared hosts, snippets and tunnels were removed from this computer. Your own hosts are unchanged.
      </p>
      <button class={plain} onclick={() => void teams.act(() => TeamService.DismissGone())}>OK</button>
    </div>
  {/if}

  {#each waiting as w (w.id)}
    <div class="rounded-2xl border border-accent/50 bg-accent/10 p-5">
      <h3 class="text-[15px] font-bold">Waiting to join {w.name}</h3>
      {#if w.safetyCode}
        <p class="mt-0.5 text-sm text-muted">
          Call the person who invited you, or meet them, and read this code to them. They approve you when they see the same one.
        </p>
        <SafetyCode code={w.safetyCode} />
      {:else}
        <p class="mt-0.5 text-sm text-muted">
          The safety code was shown until TuxShell closed. To see it again, join with the same invite code once more.
        </p>
      {/if}
      {#if w.expires}<p class="mt-2 text-xs text-subtle">The invite works until {day(w.expires)}.</p>{/if}
    </div>
  {/each}

  {#if unconfirmed.length}
    <div role="alert" class="rounded-2xl border border-warning/50 bg-warning/10 p-5">
      <h3 class="text-[15px] font-bold">{unconfirmed.length === 1 ? 'A team you didn’t join from here' : 'Teams you didn’t join from here'}</h3>
      <p class="mt-0.5 text-sm text-muted">
        The service lists {unconfirmed.join(', ')} for your account, but none of your computers asked to join. TuxShell doesn't use
        {unconfirmed.length === 1 ? 'it' : 'them'}. If you joined on another computer, sync that one first.
      </p>
    </div>
  {/if}

  {#each list as team (team.id)}
    <TeamCard {team} />
  {/each}

  {#if teams.view.ready && !list.length && !waiting.length && !form}
    <div class="{card} flex items-start gap-4">
      <span class="grid size-11 shrink-0 place-items-center rounded-2xl bg-accent/15 text-accent-text"><Icon name="users" size={22} /></span>
      <div>
        <p class="text-[15px] font-semibold">One host list for the whole team</p>
        <p class="mt-1 max-w-2xl text-sm text-muted">
          Share hosts, snippets and tunnels in vaults, and choose who can connect and who can edit. Passwords, keys and personal login
          names stay with each person: the team never sees them, and neither does the service.
        </p>
      </div>
    </div>
  {/if}
</section>
