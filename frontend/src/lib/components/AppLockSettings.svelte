<script lang="ts">
  import { isMac } from '../platform'
  import { appLock, defaultLockOptions, type Options, systemLoginName } from '../applock.svelte'
  import { keybindings } from '../keybindings.svelte'

  const id = $props.id()
  const label = 'mb-1.5 block text-xs font-medium text-muted'
  const field = 'h-9 rounded-lg border border-line bg-ground px-2.5 text-[13px] text-fg focus:border-accent focus:outline-none'
  const check = 'flex items-start gap-2.5 text-[13px]'
  const hint = 'mt-0.5 block text-xs text-subtle'
  const primary = 'h-8 rounded-[9px] bg-accent px-3.5 text-[12.5px] font-semibold text-on-accent hover:bg-accent/90 disabled:opacity-50'
  const plain = 'h-8 rounded-[9px] border border-line px-3.5 text-[12.5px] font-medium hover:bg-raised disabled:opacity-50'

  const startups: { value: string; label: string }[] = [
    { value: 'session', label: isMac ? 'The first time after the computer starts' : 'Once after each computer login' },
    { value: 'always', label: 'Every time TuxShell opens' },
    { value: 'never', label: 'Never (only after it was locked)' },
  ]
  const idles = [
    { value: 0, label: 'Never' },
    { value: 5, label: 'After 5 minutes' },
    { value: 15, label: 'After 15 minutes' },
    { value: 30, label: 'After 30 minutes' },
    { value: 60, label: 'After 1 hour' },
    { value: 240, label: 'After 4 hours' },
  ]

  const st = $derived(appLock.status)
  let form = $state<'' | 'enable' | 'password' | 'disable'>('')
  let opts = $state<Options>({ ...defaultLockOptions })
  let pw = $state('')
  let pw2 = $state('')
  let current = $state('')
  let error = $state('')
  let done = $state('')
  let busy = $state(false)

  // The options shown follow Go's until the user changes one.
  let edited = $state(false)
  $effect(() => {
    if (st.enabled && !edited) opts = { ...st.options }
  })
  const optionsChanged = $derived(
    st.enabled &&
      (opts.startup !== st.options.startup ||
        opts.idleMinutes !== st.options.idleMinutes ||
        opts.onScreenLock !== st.options.onScreenLock ||
        opts.systemUnlock !== st.options.systemUnlock ||
        opts.preferSystem !== st.options.preferSystem),
  )

  function open(f: typeof form) {
    form = f
    pw = pw2 = current = error = done = ''
    if (f === 'enable') opts = { ...defaultLockOptions }
  }

  async function run(f: () => Promise<string>, ok: string) {
    busy = true
    error = await f()
    busy = false
    if (!error) {
      done = ok
      form = ''
      edited = false
      pw = pw2 = current = ''
    }
  }

  function enable(e: SubmitEvent) {
    e.preventDefault()
    if (pw !== pw2) {
      error = "The passwords don't match."
      return
    }
    void run(() => appLock.enable(pw, $state.snapshot(opts)), 'The app lock is on.')
  }
  function saveOptions(e: SubmitEvent) {
    e.preventDefault()
    void run(() => appLock.setOptions(current, $state.snapshot(opts)), 'Saved.')
  }
  function changePassword(e: SubmitEvent) {
    e.preventDefault()
    if (pw !== pw2) {
      error = "The new passwords don't match."
      return
    }
    void run(() => appLock.changePassword(current, pw), 'The password was changed.')
  }
  function disable(e: SubmitEvent) {
    e.preventDefault()
    void run(() => appLock.disable(current), 'The app lock is off.')
  }
</script>

{#snippet optionFields()}
  <div class="grid gap-3 sm:grid-cols-2">
    <label class="grid min-w-0 grid-cols-1">
      <span class={label}>Ask for the password when TuxShell opens</span>
      <select class={field} bind:value={opts.startup} onchange={() => (edited = true)}>
        {#each startups as s (s.value)}<option value={s.value}>{s.label}</option>{/each}
      </select>
    </label>
    <label class="grid min-w-0 grid-cols-1">
      <span class={label}>Lock when TuxShell isn't used</span>
      <select class={field} bind:value={opts.idleMinutes} onchange={() => (edited = true)}>
        {#each idles as i (i.value)}<option value={i.value}>{i.label}</option>{/each}
      </select>
    </label>
  </div>
  <label class="{check} mt-3">
    <input type="checkbox" class="mt-0.5 accent-accent" bind:checked={opts.onScreenLock} onchange={() => (edited = true)} />
    <span>Lock when the screen locks or the computer sleeps</span>
  </label>
  {#if st.system}
    <label class="{check} mt-2">
      <input
        type="checkbox"
        class="mt-0.5 accent-accent"
        bind:checked={opts.systemUnlock}
        onchange={() => {
          edited = true
          if (!opts.systemUnlock) opts.preferSystem = false
        }}
      />
      <span>
        {st.system === 'touchid'
          ? "Also unlock with Touch ID or the Mac's password"
          : st.system === 'hello'
            ? 'Also unlock with Windows Hello (PIN, face or fingerprint)'
            : "Also unlock with your computer's login (its password or a fingerprint)"}
        <span class={hint}>Anyone who knows your computer's {st.system === 'hello' ? 'PIN' : 'password'} can then open TuxShell. Changing these options still needs the lock password.</span>
      </span>
    </label>
    {#if opts.systemUnlock}
      <fieldset class="mt-2 ml-6">
        <legend class={label}>Unlock by default with</legend>
        <div class="flex flex-wrap gap-x-5 gap-y-1.5">
          <label class={check}>
            <input type="radio" class="mt-0.5 accent-accent" name="{id}-default" value={true} bind:group={opts.preferSystem} onchange={() => (edited = true)} />
            <span>{st.system === 'login' ? "The computer's login" : systemLoginName(st.system)}</span>
          </label>
          <label class={check}>
            <input type="radio" class="mt-0.5 accent-accent" name="{id}-default" value={false} bind:group={opts.preferSystem} onchange={() => (edited = true)} />
            <span>The lock password</span>
          </label>
        </div>
        <span class={hint}>The default opens by itself when TuxShell locks; the other stays on the lock screen.</span>
      </fieldset>
    {/if}
  {/if}
{/snippet}

<section aria-labelledby="{id}-lock" class="mb-6 border-b border-line pb-5">
  <div class="flex items-center justify-between gap-3">
    <h4 id="{id}-lock" class="text-[13px] font-medium">
      App lock {#if st.enabled}<span class="ml-1 rounded bg-success/15 px-1.5 py-0.5 text-[11px] text-success">on</span>{/if}
    </h4>
    {#if !st.enabled && form !== 'enable'}
      <button class={primary} onclick={() => open('enable')}>Turn on…</button>
    {/if}
  </div>
  <p class={hint}>
    Hides TuxShell behind a password: when it opens, after a while without use, when the screen locks, or with the lock button
    in the title bar ({keybindings.label('lockApp') || 'no shortcut'}). Open sessions and tunnels keep running while it's locked.
  </p>
  <p class={hint}>
    It keeps out someone at your unlocked computer. It doesn't encrypt your hosts, and anyone who can open your files can turn it
    off by deleting <span class="font-mono">applock.json</span> from the settings folder. There is no other way to reset the password.
  </p>

  {#if form === 'enable'}
    <form class="mt-4 grid gap-3 rounded-xl border border-line bg-ground/50 p-4" onsubmit={enable}>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class="grid">
          <span class={label}>Lock password</span>
          <input class={field} type="password" autocomplete="new-password" required minlength="6" bind:value={pw} />
          <span class={hint}>At least 6 characters. Not your computer's or sync password, ideally.</span>
        </label>
        <label class="grid">
          <span class={label}>Type it again</span>
          <input class={field} type="password" autocomplete="new-password" required bind:value={pw2} />
        </label>
      </div>
      {@render optionFields()}
      {#if error}<p class="text-xs text-danger-text" role="alert">{error}</p>{/if}
      <div class="flex gap-2">
        <button type="submit" class={primary} disabled={busy}>{busy ? 'Turning on…' : 'Turn on the app lock'}</button>
        <button type="button" class={plain} onclick={() => open('')}>Cancel</button>
      </div>
    </form>
  {:else if st.enabled}
    <form class="mt-4 grid gap-3" onsubmit={saveOptions}>
      {@render optionFields()}
      {#if optionsChanged}
        <div class="flex flex-wrap items-end gap-2">
          <label class="grid">
            <span class={label}>Lock password, to save the change</span>
            <input class="{field} w-64" type="password" autocomplete="current-password" required bind:value={current} />
          </label>
          <button type="submit" class={primary} disabled={busy}>Save</button>
          <button
            type="button"
            class={plain}
            onclick={() => {
              edited = false
              opts = { ...st.options }
              error = ''
            }}>Undo</button
          >
        </div>
      {/if}
    </form>

    {#if form === 'password'}
      <form class="mt-4 grid gap-3 rounded-xl border border-line bg-ground/50 p-4" onsubmit={changePassword}>
        <label class="grid sm:w-1/2">
          <span class={label}>Current password</span>
          <input class={field} type="password" autocomplete="current-password" required bind:value={current} />
        </label>
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="grid">
            <span class={label}>New password</span>
            <input class={field} type="password" autocomplete="new-password" required minlength="6" bind:value={pw} />
          </label>
          <label class="grid">
            <span class={label}>Type it again</span>
            <input class={field} type="password" autocomplete="new-password" required bind:value={pw2} />
          </label>
        </div>
        {#if error}<p class="text-xs text-danger-text" role="alert">{error}</p>{/if}
        <div class="flex gap-2">
          <button type="submit" class={primary} disabled={busy}>Change password</button>
          <button type="button" class={plain} onclick={() => open('')}>Cancel</button>
        </div>
      </form>
    {:else if form === 'disable'}
      <form class="mt-4 flex flex-wrap items-end gap-2 rounded-xl border border-danger/50 bg-danger/10 p-4" onsubmit={disable}>
        <label class="grid">
          <span class={label}>Lock password, to turn the lock off</span>
          <input class="{field} w-64" type="password" autocomplete="current-password" required bind:value={current} />
        </label>
        <button type="submit" class="h-8 rounded-[9px] bg-danger px-3.5 text-[12.5px] font-semibold text-white hover:bg-danger/90 disabled:opacity-50" disabled={busy}
          >Turn off</button
        >
        <button type="button" class={plain} onclick={() => open('')}>Cancel</button>
        {#if error}<p class="basis-full text-xs text-danger-text" role="alert">{error}</p>{/if}
      </form>
    {:else}
      {#if error && !form}<p class="mt-2 text-xs text-danger-text" role="alert">{error}</p>{/if}
      <div class="mt-4 flex flex-wrap gap-2">
        <button class={plain} onclick={() => appLock.lock()}>Lock now</button>
        <button class={plain} onclick={() => open('password')}>Change password…</button>
        <button class="{plain} text-danger-text" onclick={() => open('disable')}>Turn off…</button>
      </div>
    {/if}
  {/if}
  {#if done && !error}<p class="mt-3 text-xs text-success" role="status">{done}</p>{/if}
</section>
