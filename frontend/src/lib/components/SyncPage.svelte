<script lang="ts">
  import { Browser } from '@wailsio/runtime'
  import SyncProgress from './SyncProgress.svelte'
  import { cloudSync, DEFAULT_SYNC_SERVER, syncedAgo, syncedText } from '../cloudsync.svelte'
  import { hostStore } from '../hosts.svelte'
  import { snippets } from '../snippets.svelte'
  import ForgotPassword from './ForgotPassword.svelte'
  import { prefs } from '../settings.svelte'
  import Icon from './Icon.svelte'
  import TeamsSection from './TeamsSection.svelte'
  import WorkEmails from './WorkEmails.svelte'

  // Home → Sync & Teams. The password and Secret Key live only in these fields until Go has them; the Secret Key is
  // never sent back here (the Emergency Kit is a file Go writes and opens in the browser, and a loaded kit is read by
  // Go, which returns only the file name, email and server).
  const id = $props.id()
  const field = 'h-10 w-full rounded-xl border border-line bg-panel px-3 text-sm text-fg focus:border-accent focus:outline-none'
  const primary = 'h-[42px] rounded-[13px] bg-accent px-[18px] text-sm font-bold text-on-accent hover:bg-accent/90 disabled:opacity-50'
  const plain = 'h-[42px] rounded-[13px] border border-strong bg-panel px-4 text-sm font-semibold hover:bg-raised disabled:opacity-50'
  const card = 'rounded-2xl border border-line bg-raised p-5'
  const link = 'justify-self-start text-xs font-semibold text-accent-text hover:underline'
  const PRIVACY_URL = 'https://tuxshell.io/privacy'

  let form = $state<'signup' | 'signin' | null>(null)
  let server = $state(DEFAULT_SYNC_SERVER)
  let email = $state('')
  let password = $state('')
  let confirm = $state('')
  let secretKey = $state('')
  let kitFile = $state('') // a Secret Key loaded from this Emergency Kit is waiting in Go
  let showServer = $state(false)
  let confirmSignOut = $state(false)
  let pwForm = $state(false)
  let pwCurrent = $state('')
  let pwNew = $state('')
  let pwAgain = $state('')
  let pwError = $state('')
  let pwDone = $state(false)
  let forgot = $state(false)
  let againPassword = $state('')
  let code = $state('')
  let codeError = $state('')
  let resentAt = $state(0)
  let delForm = $state(false)
  let delPassword = $state('')
  let delError = $state('')
  let formError = $state('')
  let now = $state(Date.now())

  $effect(() => {
    // Every second while "Send again" counts down, otherwise every 30 s for "Synced 5 min ago".
    const t = setInterval(() => (now = Date.now()), st.needsVerify ? 1000 : 30_000)
    return () => clearInterval(t)
  })

  const st = $derived(cloudSync.status)

  const kindLabels: Record<string, string> = { host: 'hosts', snippet: 'snippets', tunnel: 'tunnels', layout: 'saved layouts' }
  const kindLabel = (kind: string) => kindLabels[kind] ?? `${kind} records`

  function openForm(f: 'signup' | 'signin' | null) {
    if (kitFile) {
      cloudSync.forgetKit()
      kitFile = ''
    }
    form = f
    formError = ''
    cloudSync.error = ''
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault()
    formError = ''
    if (form === 'signup' && password !== confirm) {
      formError = "The passwords don't match."
      return
    }
    const ok =
      form === 'signup' ? await cloudSync.signUp(server, email, password) : await cloudSync.signIn(server, email, password, kitFile ? '' : secretKey)
    if (ok) {
      password = confirm = secretKey = kitFile = ''
      form = null
    } else if (form === 'signup' && cloudSync.status.signUpKey) {
      // The account was made but signing in failed: Go keeps its Secret Key, so Sign in works without typing it.
      form = 'signin'
      kitFile = 'the new account'
      confirm = ''
    }
  }

  function openPasswordForm(open: boolean) {
    pwForm = open
    if (open) delForm = confirmSignOut = false
    forgot = false
    pwCurrent = pwNew = pwAgain = pwError = ''
    pwDone = false
    cloudSync.error = ''
  }

  function openForgot() {
    openDeleteForm(false)
    openPasswordForm(false)
    confirmSignOut = false
    forgot = true
  }

  async function changePassword(e: SubmitEvent) {
    e.preventDefault()
    pwError = ''
    if (pwNew !== pwAgain) {
      pwError = "The new passwords don't match."
      return
    }
    if (await cloudSync.changePassword(pwCurrent, pwNew)) {
      openPasswordForm(false)
      pwDone = true
    } else {
      pwError = cloudSync.error
      cloudSync.error = ''
    }
  }

  function openSignOut() {
    openPasswordForm(false)
    openDeleteForm(false)
    confirmSignOut = true
  }

  function openDeleteForm(open: boolean) {
    delForm = open
    delPassword = delError = ''
    if (open) pwForm = confirmSignOut = forgot = false
  }

  async function deleteAccount(e: SubmitEvent) {
    e.preventDefault()
    delError = ''
    if (await cloudSync.deleteAccount(delPassword)) {
      openDeleteForm(false)
    } else {
      delError = cloudSync.error
      cloudSync.error = ''
    }
  }

  async function verifyEmail(e: SubmitEvent) {
    e.preventDefault()
    codeError = ''
    if (await cloudSync.verifyEmail(code)) {
      code = ''
    } else {
      codeError = cloudSync.error
      cloudSync.error = ''
    }
  }

  async function resendCode() {
    codeError = ''
    if (await cloudSync.resendCode()) {
      resentAt = Date.now()
    } else {
      codeError = cloudSync.error
      cloudSync.error = ''
    }
  }

  // "Send again" waits a minute between emails, like the service.
  const resendWait = $derived(Math.max(0, 60 - Math.floor((now - resentAt) / 1000)))

  async function signInAgain(e: SubmitEvent) {
    e.preventDefault()
    if (await cloudSync.signInAgain(againPassword)) {
      againPassword = ''
      void cloudSync.syncNow()
    }
  }

  async function loadKit() {
    const info = await cloudSync.loadKit()
    if (!info) return
    kitFile = info.file
    secretKey = ''
    if (info.email) email = info.email
    if (info.server) {
      server = info.server
      showServer = info.server !== DEFAULT_SYNC_SERVER
    }
  }

  function typeKey() {
    cloudSync.forgetKit()
    kitFile = ''
  }

  const moved = $derived(st.syncing || st.lastError ? '' : syncedText(st))
  const statusLine = $derived(
    st.syncing ? 'Syncing…' : st.lastError ? st.lastError : st.lastSync ? `Synced ${syncedAgo(st.lastSync, now)}` : 'Getting ready…',
  )
</script>

<main class="flex min-w-0 flex-1 flex-col gap-5 overflow-y-auto rounded-panel border border-line bg-ground px-7 py-6">
  <header class="flex flex-wrap items-center gap-3.5">
    <h1 class="font-display text-3xl font-bold tracking-[-0.03em]">Sync & Teams</h1>
    <span class="rounded-full bg-accent/15 px-2.5 py-0.5 text-xs font-semibold text-accent-text">beta</span>
  </header>

  {#if !st.signedIn && !form}
    <!-- Welcome: what it is, in three points, and two ways in. -->
    <section class="{card} flex flex-col items-start gap-5 p-7" aria-labelledby="{id}-hero">
      <span class="grid size-14 place-items-center rounded-2xl bg-accent/15 text-accent-text"><Icon name="cloud" size={30} /></span>
      <div>
        <h2 id="{id}-hero" class="font-display text-2xl font-bold tracking-[-0.02em]">Your hosts on every computer</h2>
        <p class="mt-1.5 max-w-xl text-sm text-muted">
          Add a host at work and it's there at home. Sync keeps your hosts, snippets, tunnels and layouts the same everywhere, and nobody
          else can read them, not even us.
        </p>
      </div>
      <ul class="grid w-full gap-3 sm:grid-cols-3">
        {#each [['lock', 'End-to-end encrypted', 'Encrypted on your computer with your password and a Secret Key only you have.'], ['refresh', 'Automatic', 'Changes go out a few seconds after you make them. Works offline and catches up later.'], ['shield', 'Passwords stay put', 'Saved passwords, SSH keys and history never leave this computer.']] as const as [icon, title, text] (title)}
          <li class="rounded-xl border border-line bg-panel p-3.5">
            <span class="text-accent-text"><Icon name={icon} size={17} /></span>
            <p class="mt-2 text-[13px] font-semibold">{title}</p>
            <p class="mt-0.5 text-xs leading-relaxed text-subtle">{text}</p>
          </li>
        {/each}
      </ul>
      <div class="flex flex-wrap gap-2.5">
        <button class={primary} onclick={() => openForm('signup')}>Create an account</button>
        <button class={plain} onclick={() => openForm('signin')}>I have an account</button>
      </div>
      <p class="text-xs text-subtle">
        Free for your own computers. Sync stays off until you sign in.
        <button class="text-accent-text hover:underline" onclick={() => void Browser.OpenURL(PRIVACY_URL)}>Privacy policy</button>
      </p>
    </section>
  {:else if !st.signedIn && form}
    <section class="{card} max-w-xl" aria-labelledby="{id}-form">
      <button class="text-xs text-muted hover:text-fg" onclick={() => openForm(null)}>← Back</button>
      <h2 id="{id}-form" class="mt-2 font-display text-xl font-bold">{form === 'signup' ? 'Create your sync account' : 'Sign in on this computer'}</h2>
      <p class="mt-1 text-sm text-muted">
        {form === 'signup'
          ? "You'll get an Emergency Kit with your Secret Key right after."
          : 'Use the email and password of your account, and the Secret Key from your Emergency Kit.'}
      </p>

      <form class="mt-4 grid gap-3.5" onsubmit={submit}>
        <label class="grid gap-1.5 text-xs font-medium text-muted"
          >Email
          <input class={field} type="email" autocomplete="username" required bind:value={email} />
        </label>
        <label class="grid gap-1.5 text-xs font-medium text-muted"
          >Password
          <input class={field} type="password" autocomplete={form === 'signup' ? 'new-password' : 'current-password'} required minlength="10" bind:value={password} />
          {#if form === 'signup'}<span class="font-normal text-subtle">At least 10 characters. A few words make a strong password that's easy to remember.</span>{/if}
        </label>
        {#if form === 'signup'}
          <label class="grid gap-1.5 text-xs font-medium text-muted"
            >Password again
            <input class={field} type="password" autocomplete="new-password" required bind:value={confirm} />
          </label>
        {:else}
          {#if kitFile}
            <div class="grid gap-1.5 text-xs font-medium text-muted">
              Secret Key
              <div role="status" class="flex items-center gap-2 rounded-xl border border-success/40 bg-success/10 px-3 py-2.5 text-sm text-success">
                <Icon name="check" size={15} />
                <span class="min-w-0 flex-1 truncate">Loaded from <span class="font-semibold">{kitFile}</span></span>
                {#if !st.signUpKey}
                  <button type="button" class="shrink-0 text-xs font-normal text-muted hover:text-fg hover:underline" onclick={typeKey}>Type it instead</button>
                {/if}
              </div>
            </div>
          {:else}
            <label class="grid gap-1.5 text-xs font-medium text-muted"
              >Secret Key
              <input class="{field} font-mono" type="password" autocomplete="off" spellcheck="false" required placeholder="TS2-…" bind:value={secretKey} />
              <span class="font-normal text-subtle">Paste it from your Emergency Kit, or load the kit file you saved.</span>
            </label>
            <button type="button" class="{plain} flex items-center justify-center gap-2 justify-self-start" disabled={cloudSync.busy} onclick={loadKit}>
              <Icon name="file" size={15} /> Load from Emergency Kit…
            </button>
          {/if}
        {/if}

        {#if showServer}
          <label class="grid gap-1.5 text-xs font-medium text-muted"
            >Sync server
            <input class="{field} font-mono" type="url" spellcheck="false" bind:value={server} />
            <span class="font-normal text-subtle">Only change this for your own or a test server (http:// works only on this computer).</span>
          </label>
        {:else}
          <button type="button" class="justify-self-start text-xs text-subtle hover:text-fg hover:underline" onclick={() => (showServer = true)}>Use another server…</button>
        {/if}

        {#if form === 'signup'}
          <p class="rounded-xl border border-line bg-panel p-3 text-xs leading-relaxed text-muted">
            <span class="font-semibold text-fg">We can't reset your password for you.</span> Your data is encrypted with it and
            with a Secret Key that nobody else has. If you forget the password, a computer that is still signed in can set a
            new one. With no computer signed in, the synced copy can't be opened without both (the hosts on your computers stay).
          </p>
          <p class="text-xs text-subtle">
            The server keeps your email and your encrypted records, never your password or Secret Key. Details are in the
            <button type="button" class="text-accent-text hover:underline" onclick={() => void Browser.OpenURL(PRIVACY_URL)}>privacy policy</button>.
          </p>
        {/if}
        {#if form === 'signin'}
          <p class="text-xs leading-relaxed text-subtle">
            Forgot your password? On a computer that is still signed in, open Sync & Teams, press Change password…, then Forgot your password?
          </p>
        {/if}
        {#if formError || cloudSync.error}<p role="alert" class="text-sm text-warning">{formError || cloudSync.error}</p>{/if}
        <div>
          <button type="submit" class={primary} disabled={cloudSync.busy}>
            {cloudSync.busy ? 'Working…' : form === 'signup' ? 'Create account' : 'Sign in'}
          </button>
        </div>
      </form>
    </section>
  {:else}
    {#if st.needsVerify}
      <section role="alert" class="rounded-2xl border border-accent/50 bg-accent/10 p-5" aria-labelledby="{id}-verify">
        <div class="flex items-start gap-4">
          <span class="text-accent-text"><Icon name="mail" size={22} /></span>
          <div class="min-w-0 flex-1">
            <h2 id="{id}-verify" class="text-[15px] font-bold">Check your email</h2>
            <p class="mt-0.5 text-sm text-muted">
              {#if st.codeNotSent}
                We couldn't send the code to <span class="font-semibold text-fg">{st.email}</span>. Press Send again.
              {:else}
                We sent a 6-digit code to <span class="font-semibold text-fg">{st.email}</span>. Type it here to start syncing.
              {/if}
            </p>
            <form class="mt-3 flex flex-wrap items-end gap-2" onsubmit={verifyEmail}>
              <label class="grid w-40 gap-1.5 text-xs font-medium text-muted"
                >Code
                <input
                  class="{field} font-mono tracking-[0.3em]"
                  inputmode="numeric"
                  autocomplete="one-time-code"
                  maxlength="7"
                  placeholder="123456"
                  required
                  bind:value={code}
                />
              </label>
              <button type="submit" class={primary} disabled={cloudSync.busy}>{cloudSync.busy ? 'Working…' : 'Verify'}</button>
              <button type="button" class={plain} disabled={cloudSync.busy || resendWait > 0} onclick={resendCode}>
                {resendWait > 0 ? `Send again in ${resendWait} s` : 'Send again'}
              </button>
            </form>
            {#if codeError}<p role="alert" class="mt-2 text-sm text-warning">{codeError}</p>{/if}
            <p class="mt-3 text-xs text-subtle">
              Not there? Look in spam. Wrong address? Sign out below and create the account again with the right one.
            </p>
          </div>
        </div>
      </section>
    {/if}
    {#if st.deleteKind}
      <section role="alert" class="rounded-2xl border border-warning/50 bg-warning/10 p-5" aria-labelledby="{id}-deleted">
        <div class="flex items-start gap-4">
          <span class="text-warning"><Icon name="trash" size={22} /></span>
          <div class="min-w-0 flex-1">
            <h2 id="{id}-deleted" class="text-[15px] font-bold">{st.deleteCount} {kindLabel(st.deleteKind)} were deleted on this computer</h2>
            <p class="mt-0.5 text-sm text-muted">
              Sync stopped before deleting them on your other computers too. If you deleted them on purpose, delete them everywhere.
              If they went missing (for example after restoring a backup), bring them back from the synced copy.
            </p>
            <div class="mt-3 flex flex-wrap gap-2">
              <button type="button" class={primary} disabled={cloudSync.busy} onclick={() => void cloudSync.restoreDeleted()}>Bring them back</button>
              <button type="button" class="{plain} text-danger-text" disabled={cloudSync.busy} onclick={() => void cloudSync.confirmDeletions()}>Delete everywhere</button>
            </div>
          </div>
        </div>
      </section>
    {/if}
    {#if st.needsPassword}
      <section role="alert" class="rounded-2xl border border-warning/50 bg-warning/10 p-5" aria-labelledby="{id}-again">
        <div class="flex items-start gap-4">
          <span class="text-warning"><Icon name="lock" size={22} /></span>
          <div class="min-w-0 flex-1">
            <h2 id="{id}-again" class="text-[15px] font-bold">Sign in again</h2>
            <p class="mt-0.5 text-sm text-muted">
              The password was changed, or the account deleted, on another computer. Sync is paused here; your hosts and snippets
              stay as they are. Type the new password, or sign out if the account is gone.
            </p>
            <form class="mt-3 flex flex-wrap items-end gap-2" onsubmit={signInAgain}>
              <label class="grid min-w-64 flex-1 gap-1.5 text-xs font-medium text-muted"
                >Password for {st.email}
                <input class={field} type="password" autocomplete="current-password" required bind:value={againPassword} />
              </label>
              <button type="submit" class={primary} disabled={cloudSync.busy}>{cloudSync.busy ? 'Working…' : 'Sign in'}</button>
              <button type="button" class={plain} disabled={cloudSync.busy} onclick={() => void cloudSync.signOut()}>Sign out</button>
            </form>
          </div>
        </div>
      </section>
    {/if}
    {#if st.kitPending}
      <section role="alert" class="flex flex-wrap items-center gap-4 rounded-2xl border border-warning/50 bg-warning/10 p-5" aria-labelledby="{id}-kit">
        <span class="text-warning"><Icon name="alert" size={22} /></span>
        <div class="min-w-0 flex-1">
          <h2 id="{id}-kit" class="text-[15px] font-bold">Save your Emergency Kit now</h2>
          <p class="mt-0.5 text-sm text-muted">
            It has your Secret Key. You need it with your password on your other computers, and nobody can reset it for you.
            Print it or keep it in your password manager, then delete the file.
          </p>
        </div>
        <button class={primary} disabled={cloudSync.busy} onclick={() => void cloudSync.saveKit()}>Save Emergency Kit…</button>
      </section>
    {/if}

    <section class="{card} flex flex-wrap items-center gap-4" aria-labelledby="{id}-status">
      <span
        class="grid size-12 place-items-center rounded-2xl {cloudSync.state === 'problem' ? 'bg-warning/15 text-warning' : 'bg-success/15 text-success'}"
        class:animate-pulse={st.syncing}
      >
        <Icon name={cloudSync.state === 'problem' ? 'cloudOff' : 'cloudCheck'} size={26} />
      </span>
      <div class="min-w-0 flex-1">
        <h2 id="{id}-status" class="text-[15px] font-bold" role="status">{statusLine}</h2>
        <p class="mt-0.5 text-sm text-subtle">
          {hostStore.list.length} {hostStore.list.length === 1 ? 'host' : 'hosts'} and {snippets.list.length}
          {snippets.list.length === 1 ? 'snippet' : 'snippets'}{moved ? ` · last sync: ${moved}` : ''} · syncs a few seconds after each change and every few minutes
        </p>
        {#if cloudSync.progress}
          {@const p = cloudSync.progress}
          <SyncProgress progress={p} where={p.vaultId ? (hostStore.vault(p.vaultId)?.name ?? 'team vault') : hostStore.vaults.length ? 'My hosts' : ''} />
        {/if}
      </div>
      <button class={primary} disabled={cloudSync.busy || st.syncing} onclick={() => void cloudSync.syncNow()}>Sync now</button>
    </section>
    {#if cloudSync.error}<p role="alert" class="-mt-2 text-sm text-warning">{cloudSync.error}</p>{/if}

    <div class="grid gap-4 lg:grid-cols-2">
      <section class={card} aria-labelledby="{id}-acct">
        <h2 id="{id}-acct" class="text-xs font-semibold tracking-wider text-subtle uppercase">Account</h2>
        <p class="mt-2 text-[15px] font-semibold">{st.email}</p>
        {#if st.server !== DEFAULT_SYNC_SERVER}<p class="mt-0.5 font-mono text-xs text-subtle">{st.server}</p>{/if}
        {#if !st.needsPassword}{#key st.email}<WorkEmails />{/key}{/if}
        <div class="mt-4 flex flex-wrap gap-2">
          {#if !st.kitPending}<button class={plain} disabled={cloudSync.busy} onclick={() => void cloudSync.saveKit()}>Save Emergency Kit…</button>{/if}
          {#if !st.needsPassword}<button class={plain} disabled={cloudSync.busy} onclick={() => openPasswordForm(true)}>Change password…</button>{/if}
          <button class={plain} disabled={cloudSync.busy} onclick={openSignOut}>Sign out…</button>
          {#if !st.needsPassword}
            <button class="{plain} text-danger-text" disabled={cloudSync.busy} onclick={() => openDeleteForm(true)}>Delete account…</button>
          {/if}
        </div>
        {#if delForm}
          <form class="mt-3 grid gap-3 rounded-xl border border-danger/50 bg-danger/10 p-3" aria-labelledby="{id}-del" onsubmit={deleteAccount}>
            <h3 id="{id}-del" class="text-sm font-semibold">Delete your sync account?</h3>
            <p class="text-xs leading-relaxed text-muted">
              Your account and everything synced to the service are deleted for good. Hosts and snippets stay on every
              computer, but they stop syncing. This can't be undone.
            </p>
            <label class="grid gap-1.5 text-xs font-medium text-muted"
              >Password for {st.email}
              <input class={field} type="password" autocomplete="current-password" required bind:value={delPassword} />
            </label>
            <button type="button" class={link} onclick={openForgot}>Forgot your password?</button>
            {#if delError}<p role="alert" class="text-sm text-warning">{delError}</p>{/if}
            <div class="flex gap-2">
              <button type="submit" class="rounded-lg bg-danger px-3 py-1.5 text-sm font-semibold text-white hover:bg-danger/90 disabled:opacity-50" disabled={cloudSync.busy}
                >{cloudSync.busy ? 'Deleting…' : 'Delete account'}</button
              >
              <button type="button" class="rounded-lg px-3 py-1.5 text-sm text-muted hover:bg-raised hover:text-fg" onclick={() => openDeleteForm(false)}>Cancel</button>
            </div>
          </form>
        {/if}
        {#if pwDone}
          <p role="status" class="mt-3 rounded-xl border border-success/40 bg-success/10 px-3 py-2 text-xs text-success">
            ✓ Password changed. Your other computers will ask for the new one. Your Emergency Kit is still valid.
          </p>
        {/if}
        {#if pwForm}
          <form class="mt-3 grid gap-3 rounded-xl border border-line bg-panel p-3" aria-labelledby="{id}-pw" onsubmit={changePassword}>
            <h3 id="{id}-pw" class="text-sm font-semibold">Change password</h3>
            <label class="grid gap-1.5 text-xs font-medium text-muted"
              >Current password
              <input class={field} type="password" autocomplete="current-password" required bind:value={pwCurrent} />
            </label>
            <button type="button" class={link} onclick={openForgot}>Forgot your password?</button>
            <label class="grid gap-1.5 text-xs font-medium text-muted"
              >New password
              <input class={field} type="password" autocomplete="new-password" required minlength="10" bind:value={pwNew} />
              <span class="font-normal text-subtle">At least 10 characters. Your other computers will ask for it once.</span>
            </label>
            <label class="grid gap-1.5 text-xs font-medium text-muted"
              >New password again
              <input class={field} type="password" autocomplete="new-password" required bind:value={pwAgain} />
            </label>
            {#if pwError}<p role="alert" class="text-sm text-warning">{pwError}</p>{/if}
            <div class="flex gap-2">
              <button type="submit" class="rounded-lg bg-accent px-3 py-1.5 text-sm font-semibold text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={cloudSync.busy}
                >{cloudSync.busy ? 'Changing…' : 'Change password'}</button
              >
              <button type="button" class="rounded-lg px-3 py-1.5 text-sm text-muted hover:bg-raised hover:text-fg" onclick={() => openPasswordForm(false)}>Cancel</button>
            </div>
          </form>
        {/if}
        {#if forgot && !st.needsPassword}
          <ForgotPassword
            ondone={() => {
              forgot = false
              pwDone = true
            }}
            oncancel={() => (forgot = false)}
          />
        {/if}
        {#if confirmSignOut}
          <div role="alertdialog" aria-labelledby="{id}-out" class="mt-3 rounded-xl border border-line bg-panel p-3 text-sm">
            <p id="{id}-out">Sign out on this computer? Your hosts and snippets stay here, and your other computers keep syncing.{hostStore.vaults.length ? ' The hosts of your teams leave this computer until you sign in again.' : ''}</p>
            <p class="mt-2 text-xs leading-relaxed text-muted">
              To sign in again you need your password and the Secret Key from your Emergency Kit.
              {#if !st.needsPassword && !st.needsVerify}
                Not sure of the password? <button type="button" class="font-semibold text-accent-text hover:underline" onclick={openForgot}>Set a new one first</button>
              {/if}
            </p>
            <div class="mt-3 flex gap-2">
              <button class="rounded-lg px-3 py-1.5 text-muted hover:bg-raised hover:text-fg" onclick={() => (confirmSignOut = false)}>Cancel</button>
              <button
                class="rounded-lg bg-accent px-3 py-1.5 font-semibold text-on-accent hover:bg-accent/90"
                onclick={async () => {
                  confirmSignOut = false
                  await cloudSync.signOut()
                }}>Sign out</button
              >
            </div>
          </div>
        {/if}
      </section>

      <section class={card} aria-labelledby="{id}-what">
        <h2 id="{id}-what" class="text-xs font-semibold tracking-wider text-subtle uppercase">What syncs</h2>
        <ul class="mt-2 grid gap-1.5 text-sm">
          <li class="flex gap-2"><span class="text-success"><Icon name="check" size={16} /></span>Hosts, groups, jump hosts, 1Password and KeePassXC references</li>
          <li class="flex gap-2"><span class="text-success"><Icon name="check" size={16} /></span>Snippets, tunnels, saved layouts and the order of host groups</li>
          {#if prefs.value.syncPreferences}
            <li class="flex gap-2"><span class="text-success"><Icon name="check" size={16} /></span>Themes, fonts, terminal profiles and shortcuts (Linux and macOS apart)</li>
          {/if}
          <li class="flex gap-2 text-muted"><span class="text-subtle"><Icon name="x" size={16} /></span>Saved passwords, SSH keys, clipboard, recordings, history, background images and settings of this computer, such as the window and app lock</li>
        </ul>
        <label class="mt-3.5 flex items-start gap-2.5 border-t border-line pt-3.5 text-sm">
          <input type="checkbox" class="mt-0.5 size-4 accent-accent" checked={prefs.value.syncPreferences} onchange={(e) => prefs.setSyncPreferences(e.currentTarget.checked)} />
          <span>
            <span class="block font-semibold">Sync preferences</span>
            <span class="mt-0.5 block text-xs leading-relaxed text-muted">Turn it off to keep this computer's own look and shortcuts.</span>
          </span>
        </label>
      </section>
    </div>
  {/if}

  {#if st.signedIn}
    {#if !st.needsVerify && !st.needsPassword}<TeamsSection />{/if}
  {:else}
    <section class={card} aria-labelledby="{id}-teams">
      <div class="flex flex-wrap items-center gap-3">
        <span class="grid size-11 place-items-center rounded-2xl bg-accent/15 text-accent-text"><Icon name="users" size={22} /></span>
        <h2 id="{id}-teams" class="font-display text-xl font-bold">TuxShell for Teams</h2>
      </div>
      <p class="mt-2 max-w-2xl text-sm text-muted">One host list for the whole team, with the same end-to-end encryption. Sign in to create a team or join one.</p>
      <ul class="mt-4 grid gap-3 sm:grid-cols-3">
        {#each [['server', 'Shared vaults', 'Hosts, snippets and tunnels the whole team sees and keeps up to date.'], ['users', 'Members and access', 'Invite people and choose who can connect and who can edit, vault by vault.'], ['lock', 'Logins stay personal', 'Passwords, keys and personal login names never go to the team.']] as const as [icon, title, text] (title)}
          <li class="rounded-xl border border-line bg-panel p-3.5">
            <span class="text-accent-text"><Icon name={icon} size={17} /></span>
            <p class="mt-2 text-[13px] font-semibold">{title}</p>
            <p class="mt-0.5 text-xs leading-relaxed text-subtle">{text}</p>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
</main>
