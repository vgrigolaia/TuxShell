<script lang="ts">
  import { cloudSync, DEFAULT_SYNC_SERVER } from '../cloudsync.svelte'

  // Preferences → Sync and Teams. The password and Secret Key are only in these fields until Go has them; the
  // Secret Key is never sent back here (the Emergency Kit is written to a file by Go).
  const id = $props.id()
  const field = 'h-9 w-full rounded-lg border border-line bg-ground px-2.5 text-[13px] text-fg focus:border-accent focus:outline-none'
  const primary = 'h-8 rounded-[9px] bg-accent px-3.5 text-[12.5px] font-semibold text-on-accent hover:bg-accent/90 disabled:opacity-50'
  const plain = 'h-8 rounded-[9px] border border-line px-3 text-[12.5px] text-muted hover:bg-raised hover:text-fg disabled:opacity-50'

  let mode = $state<'signup' | 'signin'>('signup')
  let server = $state(DEFAULT_SYNC_SERVER)
  let email = $state('')
  let password = $state('')
  let confirm = $state('')
  let secretKey = $state('')
  let showServer = $state(false)
  let confirmSignOut = $state(false)
  let formError = $state('')

  const st = $derived(cloudSync.status)

  function clearSecrets() {
    password = ''
    confirm = ''
    secretKey = ''
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault()
    formError = ''
    if (mode === 'signup' && password !== confirm) {
      formError = "The passwords don't match."
      return
    }
    const ok =
      mode === 'signup' ? await cloudSync.signUp(server, email, password) : await cloudSync.signIn(server, email, password, secretKey)
    if (ok) clearSecrets()
  }

  function ago(ms: number): string {
    if (!ms) return 'not yet'
    const s = Math.round((Date.now() - ms) / 1000)
    if (s < 60) return 'just now'
    if (s < 3600) return `${Math.round(s / 60)} min ago`
    return new Date(ms).toLocaleString()
  }
</script>

<h3 class="sr-only">Sync and Teams</h3>
<p class="text-[13px] text-muted">
  Keep your hosts and snippets the same on all your computers. Everything is encrypted on this computer before it's
  sent, with your password and a Secret Key that only you have: the sync service can't read it.
  <span class="rounded bg-accent/15 px-1.5 py-0.5 text-[11px] text-accent-text">beta</span>
</p>
<ul class="mt-2 list-disc pl-5 text-xs leading-relaxed text-subtle">
  <li>Synced: hosts (with their groups, jump hosts and 1Password or KeePassXC references) and snippets.</li>
  <li>Not synced: saved passwords, SSH keys, clipboard history, recordings and connection history. They stay on this computer.</li>
  <li>Sync is off until you sign in. Signing out keeps everything on this computer.</li>
</ul>

{#if st.signedIn}
  <section aria-labelledby="{id}-account" class="mt-5 border-t border-line pt-5">
    <h4 id="{id}-account" class="text-[13px] font-medium">Signed in as {st.email}</h4>
    {#if st.server !== DEFAULT_SYNC_SERVER}<p class="mt-0.5 text-xs text-subtle">Server: {st.server}</p>{/if}

    {#if st.kitPending}
      <div role="alert" class="mt-3 rounded-lg border border-warning/40 bg-warning/10 p-3 text-xs">
        <p class="font-medium text-fg">Save your Emergency Kit now</p>
        <p class="mt-1 text-muted">
          It holds your Secret Key. You need it with your password to sign in on another computer, and nobody can
          reset it for you. Print it or keep it in your password manager, then delete the file.
        </p>
        <button class="{primary} mt-2" disabled={cloudSync.busy} onclick={() => void cloudSync.saveKit()}>Save Emergency Kit…</button>
      </div>
    {/if}

    <p class="mt-3 text-xs {st.lastError ? 'text-warning' : 'text-muted'}" role="status">
      {#if st.syncing}Syncing…{:else if st.lastError}{st.lastError}{:else}Last synced {ago(st.lastSync)}.{/if}
    </p>
    <p class="mt-1 text-xs text-subtle">Syncs a few seconds after you change something here, and every few minutes.</p>

    <div class="mt-3 flex flex-wrap gap-2">
      <button class={primary} disabled={cloudSync.busy || st.syncing} onclick={() => void cloudSync.syncNow()}>Sync now</button>
      {#if !st.kitPending}
        <button class={plain} disabled={cloudSync.busy} onclick={() => void cloudSync.saveKit()}>Save Emergency Kit…</button>
      {/if}
      <button class={plain} disabled={cloudSync.busy} onclick={() => (confirmSignOut = true)}>Sign out…</button>
    </div>

    {#if confirmSignOut}
      <div role="alertdialog" aria-labelledby="{id}-out" class="mt-3 rounded-lg border border-line bg-raised p-3 text-xs">
        <p id="{id}-out" class="text-fg">Sign out of sync on this computer? Your hosts and snippets stay here, and the synced copy stays on your other computers.</p>
        <div class="mt-2 flex gap-2">
          <button class={plain} onclick={() => (confirmSignOut = false)}>Cancel</button>
          <button
            class={primary}
            onclick={async () => {
              confirmSignOut = false
              await cloudSync.signOut()
            }}>Sign out</button
          >
        </div>
      </div>
    {/if}
  </section>
{:else}
  <section aria-labelledby="{id}-form" class="mt-5 border-t border-line pt-5">
    <h4 id="{id}-form" class="sr-only">{mode === 'signup' ? 'Create an account' : 'Sign in'}</h4>
    <div class="flex gap-1 rounded-[10px] bg-ground p-1 text-[12.5px]" role="radiogroup" aria-label="Account">
      {#each [['signup', 'Create an account'], ['signin', 'Sign in']] as const as [m, name] (m)}
        <button
          type="button"
          role="radio"
          aria-checked={mode === m}
          class="flex-1 rounded-lg px-3 py-1.5 {mode === m ? 'bg-raised font-medium text-fg' : 'text-muted hover:text-fg'}"
          onclick={() => {
            mode = m
            formError = ''
            cloudSync.error = ''
          }}>{name}</button
        >
      {/each}
    </div>

    <form class="mt-4 grid max-w-md gap-3" onsubmit={submit}>
      <label class="grid gap-1 text-xs text-muted"
        >Email
        <input class={field} type="email" autocomplete="username" required bind:value={email} />
      </label>
      <label class="grid gap-1 text-xs text-muted"
        >Password
        <input class={field} type="password" autocomplete={mode === 'signup' ? 'new-password' : 'current-password'} required minlength="10" bind:value={password} />
        {#if mode === 'signup'}<span class="text-subtle">At least 10 characters. A passphrase of a few words is easiest to remember.</span>{/if}
      </label>
      {#if mode === 'signup'}
        <label class="grid gap-1 text-xs text-muted"
          >Password again
          <input class={field} type="password" autocomplete="new-password" required bind:value={confirm} />
        </label>
      {:else}
        <label class="grid gap-1 text-xs text-muted"
          >Secret Key
          <input class="{field} font-mono" type="password" autocomplete="off" spellcheck="false" required placeholder="TS1-…" bind:value={secretKey} />
          <span class="text-subtle">From your Emergency Kit.</span>
        </label>
      {/if}

      {#if showServer}
        <label class="grid gap-1 text-xs text-muted"
          >Sync server
          <input class="{field} font-mono" type="url" spellcheck="false" bind:value={server} />
          <span class="text-subtle">Leave it as it is unless you run your own or a test server (http:// only on this computer).</span>
        </label>
      {:else}
        <button type="button" class="justify-self-start text-xs text-accent-text hover:underline" onclick={() => (showServer = true)}>Change server…</button>
      {/if}

      {#if mode === 'signup'}
        <p class="text-xs text-subtle">
          After creating the account you'll save an Emergency Kit with your Secret Key. If you lose both your password and
          the Secret Key, the synced copy can't be opened; the hosts on your computers stay.
        </p>
      {/if}

      {#if formError || cloudSync.error}
        <p role="alert" class="text-xs text-warning">{formError || cloudSync.error}</p>
      {/if}
      <div>
        <button type="submit" class={primary} disabled={cloudSync.busy}>
          {cloudSync.busy ? 'Working…' : mode === 'signup' ? 'Create account' : 'Sign in'}
        </button>
      </div>
    </form>
  </section>
{/if}

<section aria-labelledby="{id}-teams" class="mt-6 border-t border-line pt-5">
  <h4 id="{id}-teams" class="text-[13px] font-medium">Teams</h4>
  <p class="mt-1 text-xs text-muted">
    Shared hosts for a team, with members and permissions, are coming. They'll use the same account and the same
    end-to-end encryption.
  </p>
</section>
