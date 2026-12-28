<script lang="ts">
  import { untrack } from 'svelte'
  import { cloudSync } from '../cloudsync.svelte'

  // Sync & Teams → Account: a new password without the current one. This computer is signed in, so it has the account's
  // keys; the emailed code proves that the user is the one asking.
  let { ondone, oncancel }: { ondone: () => void; oncancel: () => void } = $props()

  const id = $props.id()
  const field = 'h-10 w-full rounded-xl border border-line bg-panel px-3 text-sm text-fg focus:border-accent focus:outline-none'
  const small = 'rounded-lg px-3 py-1.5 text-sm text-muted hover:bg-raised hover:text-fg disabled:opacity-50'
  const go = 'rounded-lg bg-accent px-3 py-1.5 text-sm font-semibold text-on-accent hover:bg-accent/90 disabled:opacity-50'

  const email = untrack(() => cloudSync.status.email)
  let sentAt = $state(0)
  let now = $state(Date.now())
  let code = $state('')
  let next = $state('')
  let again = $state('')
  let error = $state('')
  let codeInput = $state<HTMLInputElement>()

  // "Send again" waits a minute between emails, like the service.
  const wait = $derived(Math.max(0, 60 - Math.floor((now - sentAt) / 1000)))

  $effect(() => {
    if (!sentAt) return
    const t = setInterval(() => (now = Date.now()), 1000)
    return () => clearInterval(t)
  })

  $effect(() => codeInput?.focus())

  async function run(f: Promise<boolean>) {
    error = ''
    const ok = await f
    if (!ok) {
      error = cloudSync.error
      cloudSync.error = ''
    }
    return ok
  }

  async function send() {
    if (await run(cloudSync.requestPasswordCode())) {
      sentAt = now = Date.now()
      code = ''
    }
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault()
    if (!sentAt) return void send()
    if (next !== again) {
      error = "The new passwords don't match."
      return
    }
    if (await run(cloudSync.resetPassword(code, next))) ondone()
  }
</script>

<form class="mt-3 grid gap-3 rounded-xl border border-line bg-panel p-3" aria-labelledby="{id}-title" onsubmit={submit}>
  <h3 id="{id}-title" class="text-sm font-semibold">Set a new password</h3>
  {#if !sentAt}
    <p class="text-xs leading-relaxed text-muted">
      This computer is still signed in, so you can set a new password without the old one. We'll email a code to
      <span class="font-semibold break-words text-fg">{email}</span>. Your hosts, teams and Emergency Kit stay as they are.
    </p>
  {:else}
    <label class="grid gap-1.5 text-xs font-medium text-muted"
      ><span class="break-words">Code sent to {email}</span>
      <input
        class="{field} font-mono tracking-widest"
        inputmode="numeric"
        autocomplete="one-time-code"
        maxlength="8"
        required
        placeholder="123456"
        bind:this={codeInput}
        bind:value={code}
      />
      <span class="font-normal text-subtle">It works for 15 minutes. Look in the spam folder too.</span>
    </label>
    <label class="grid gap-1.5 text-xs font-medium text-muted"
      >New password
      <input class={field} type="password" autocomplete="new-password" required minlength="10" bind:value={next} />
      <span class="font-normal text-subtle">At least 10 characters. Your other computers will ask for it once.</span>
    </label>
    <label class="grid gap-1.5 text-xs font-medium text-muted"
      >New password again
      <input class={field} type="password" autocomplete="new-password" required bind:value={again} />
    </label>
  {/if}
  {#if error}<p role="alert" class="text-sm text-warning">{error}</p>{/if}
  <div class="flex flex-wrap gap-2">
    <button type="submit" class={go} disabled={cloudSync.busy}>{cloudSync.busy ? 'Working…' : sentAt ? 'Set new password' : 'Send code'}</button>
    {#if sentAt}
      <button type="button" class={small} disabled={cloudSync.busy || wait > 0} onclick={() => void send()}>{wait > 0 ? `Send again (${wait})` : 'Send again'}</button>
    {/if}
    <button type="button" class={small} onclick={oncancel}>Cancel</button>
  </div>
</form>
