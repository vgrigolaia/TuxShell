<script lang="ts">
  import * as TeamService from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/cloudsync/teamservice'
  import { errorMessage } from '../hosts.svelte'
  import { aboutRecord, byDay, sentence, type Activity } from '../teamActivity'
  import { teams } from '../teams.svelte'

  // Who did what in a team, newest first.
  interface Props {
    id: string
    teamId: string
    name: string
  }
  let { id, teamId, name }: Props = $props()

  const PAGE = 50
  let list = $state<Activity[] | null>(null)
  let error = $state('')
  let only = $state<'all' | 'shared' | 'team'>('all')
  let shown = $state(PAGE)

  // Again after every sync, which is when something new can be here.
  $effect(() => {
    void teams.view
    const team = teamId
    let old = false
    TeamService.Activity(team)
      .then((l) => {
        if (old) return
        list = l ?? []
        error = ''
      })
      .catch((e: unknown) => {
        if (!old) error = errorMessage(e)
      })
    return () => (old = true)
  })

  const wanted = $derived((list ?? []).filter((a) => only === 'all' || aboutRecord(a) === (only === 'shared')))
  const dayOf = (unix: number) => new Date(unix * 1000).toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' })
  const timeOf = (unix: number) => new Date(unix * 1000).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  const days = $derived(byDay(wanted.slice(0, shown), dayOf))
</script>

<div {id} class="mt-1.5 rounded-xl border border-line bg-panel p-3.5">
  <div role="radiogroup" aria-label="Activity in {name}" class="flex w-fit gap-1 rounded-[11px] border border-line bg-ground p-1">
    {#each [['all', 'All'], ['shared', 'Hosts and snippets'], ['team', 'Team']] as const as [value, text] (value)}
      <button
        role="radio"
        aria-checked={only === value}
        class="h-7 rounded-lg px-3 text-xs font-semibold {only === value ? 'bg-accent-chip text-accent-ink' : 'text-muted hover:text-fg'}"
        onclick={() => {
          only = value
          shown = PAGE
        }}>{text}</button
      >
    {/each}
  </div>

  {#if error}
    <p role="alert" class="mt-3 text-sm text-warning">Couldn't read the activity: {error}</p>
  {:else if list && !wanted.length}
    <p class="mt-3 text-sm text-subtle">Nothing here yet.</p>
  {/if}

  <div class="mt-3 flex max-h-[420px] flex-col gap-4 overflow-y-auto">
    {#each days as d (d.lines[0])}
      <section aria-label={d.day}>
        <h5 class="mb-1.5 text-xs font-semibold text-muted">{d.day}</h5>
        <ul class="flex flex-col gap-1.5">
          {#each d.lines as a (a)}
            <li class="flex gap-3 text-sm">
              <time class="w-16 shrink-0 pt-px whitespace-nowrap text-xs text-subtle tabular-nums" datetime={new Date(a.at * 1000).toISOString()}>{timeOf(a.at)}</time>
              <span class="min-w-0 break-words text-muted"><span class="font-semibold text-fg">{a.me ? 'You' : a.who || 'Someone who left'}</span> {sentence(a)}</span>
            </li>
          {/each}
        </ul>
      </section>
    {/each}
    {#if wanted.length > shown}
      <button class="self-start rounded-lg px-2.5 py-1.5 text-xs font-semibold text-accent-text hover:bg-raised" onclick={() => (shown += PAGE)}>Show more</button>
    {/if}
  </div>

  <p class="mt-3 border-t border-line pt-3 text-xs text-subtle">
    Changes to shared hosts are kept for 90 days, encrypted, and seen only by those who can open the vault. Connections, commands and passwords are never recorded. Computers with TuxShell 1.13.1 or older don't add their
    changes here.
  </p>
</div>
