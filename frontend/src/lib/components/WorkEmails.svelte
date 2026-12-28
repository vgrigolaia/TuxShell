<script lang="ts">
  import { cloudSync } from '../cloudsync.svelte'
  import { teams } from '../teams.svelte'
  import Icon from './Icon.svelte'

  // Sync & Teams → Account: more addresses of the user, so a company can invite them at their work address.
  const id = $props.id()
  const field = 'h-10 w-full rounded-xl border border-line bg-panel px-3 text-sm text-fg focus:border-accent focus:outline-none'
  const small = 'rounded-lg px-3 py-1.5 text-sm text-muted hover:bg-raised hover:text-fg disabled:opacity-50'
  const MAX = 5

  let open = $state(false)
  let email = $state('')
  let code = $state('')
  let error = $state('')
  let sentAt = $state(0)
  let now = $state(Date.now())

  const list = $derived(cloudSync.emails.emails ?? [])
  const adding = $derived(cloudSync.emails.adding)
  // "Send again" waits a minute between emails, like the service.
  const wait = $derived(Math.max(0, 60 - Math.floor((now - sentAt) / 1000)))

  $effect(() => {
    void cloudSync.loadEmails()
    return () => cloudSync.forgetEmails()
  })

  $effect(() => {
    if (!adding) return
    const t = setInterval(() => (now = Date.now()), 1000)
    return () => clearInterval(t)
  })

  /** The teams that know the user by this address: it can't be removed while there are any. */
  const usedIn = (address: string) =>
    (teams.view.teams ?? []).filter((t) => (t.members ?? []).some((m) => m.me && m.email === address)).map((t) => t.name)

  async function run(f: Promise<boolean>) {
    error = ''
    const ok = await f
    if (!ok) {
      error = cloudSync.error
      cloudSync.error = ''
    }
    return ok
  }

  async function send(address: string) {
    if (await run(cloudSync.addEmail(address))) {
      sentAt = now = Date.now()
      code = email = ''
      open = false
    }
  }
</script>

{#if cloudSync.emails.available}
  <div class="mt-3 grid gap-2">
    {#if list.length}
      <ul class="grid gap-1.5" aria-label="Work emails">
        {#each list as address (address)}
          {@const used = usedIn(address)}
          <li class="flex min-h-9 items-center gap-2 rounded-xl border border-line bg-panel py-1 pr-1.5 pl-3">
            <span class="min-w-0 flex-1">
              <span class="block truncate text-sm" title={address}>{address}</span>
              {#if used.length}<span class="block truncate text-xs text-subtle">Used in {used.join(', ')}</span>{/if}
            </span>
            {#if !used.length}
              <button
                class="grid size-7 place-items-center rounded-lg text-subtle hover:bg-raised hover:text-fg disabled:opacity-50"
                aria-label="Remove {address}"
                title="Remove"
                disabled={cloudSync.busy}
                onclick={() => void run(cloudSync.removeEmail(address))}><Icon name="x" size={14} /></button
              >
            {/if}
          </li>
        {/each}
      </ul>
    {/if}

    {#if adding}
      <form
        class="grid gap-3 rounded-xl border border-line bg-panel p-3"
        aria-labelledby="{id}-code"
        onsubmit={async (e) => {
          e.preventDefault()
          if (await run(cloudSync.verifyAddedEmail(code))) code = ''
        }}
      >
        <label id="{id}-code" class="grid gap-1.5 text-xs font-medium text-muted"
          ><span class="break-words">Code sent to {adding}</span>
          <input class="{field} font-mono tracking-widest" inputmode="numeric" autocomplete="one-time-code" maxlength="8" required placeholder="123456" bind:value={code} />
          <span class="font-normal text-subtle">It works for 15 minutes. Look in the spam folder too.</span>
        </label>
        <div class="flex flex-wrap gap-2">
          <button type="submit" class="rounded-lg bg-accent px-3 py-1.5 text-sm font-semibold text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={cloudSync.busy}
            >{cloudSync.busy ? 'Working…' : 'Add address'}</button
          >
          <button type="button" class={small} disabled={cloudSync.busy || wait > 0} onclick={() => void send(adding)}>{wait > 0 ? `Send again (${wait})` : 'Send again'}</button>
          <button type="button" class={small} disabled={cloudSync.busy} onclick={() => void run(cloudSync.removeEmail(adding))}>Cancel</button>
        </div>
      </form>
    {:else if open}
      <form
        class="grid gap-3 rounded-xl border border-line bg-panel p-3"
        aria-label="Add a work email"
        onsubmit={(e) => {
          e.preventDefault()
          void send(email)
        }}
      >
        <label class="grid gap-1.5 text-xs font-medium text-muted"
          >Work email
          <input class={field} type="email" autocomplete="off" required bind:value={email} />
          <span class="font-normal text-subtle"
            >For invites a company sends to this address. Its team sees only this one, not your other addresses. You still sign in with {cloudSync.status.email}.</span
          >
        </label>
        <div class="flex gap-2">
          <button type="submit" class="rounded-lg bg-accent px-3 py-1.5 text-sm font-semibold text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={cloudSync.busy}
            >{cloudSync.busy ? 'Sending…' : 'Send code'}</button
          >
          <button type="button" class={small} onclick={() => ((open = false), (error = ''))}>Cancel</button>
        </div>
      </form>
    {:else if list.length < MAX}
      <button class="justify-self-start text-sm font-semibold text-accent-text hover:underline" onclick={() => ((open = true), (error = ''))}>Add a work email…</button>
    {/if}
    {#if error}<p role="alert" class="text-sm text-warning">{error}</p>{/if}
  </div>
{/if}
