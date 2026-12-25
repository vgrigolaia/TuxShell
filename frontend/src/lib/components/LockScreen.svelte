<script lang="ts">
  import { onMount } from 'svelte'
  import { Window } from '@wailsio/runtime'
  import { isMac } from '../platform'
  import { appLock } from '../applock.svelte'
  import Logo from './Logo.svelte'
  import Icon from './Icon.svelte'

  const id = $props.id()
  let password = $state('')
  let error = $state('')
  let busy = $state(false)
  let input = $state<HTMLInputElement>()
  let dialog = $state<HTMLDialogElement>()
  // Counts down a wait after wrong passwords.
  let waitUntil = $state(0)
  let now = $state(Date.now())

  const wait = $derived(Math.max(0, Math.ceil((waitUntil - now) / 1000)))

  $effect(() => {
    if (appLock.status.retryInMs > 0) waitUntil = Date.now() + appLock.status.retryInMs
  })

  // Modal dialogs (Preferences, Quick connect…) live in the browser's top layer, above any z-index. The lock screen is
  // a modal dialog too, and goes back on top whenever another one opens while it's shown.
  function raise() {
    if (!dialog) return
    if (dialog.open) dialog.close()
    dialog.showModal()
    input?.focus()
  }

  onMount(() => {
    raise()
    const others = new MutationObserver((changes) => {
      if (changes.some((c) => c.target !== dialog && c.target instanceof HTMLDialogElement && c.target.open)) raise()
    })
    others.observe(document.body, { subtree: true, attributes: true, attributeFilter: ['open'] })
    const t = setInterval(() => (now = Date.now()), 500)
    // Focus back to the password box when the window comes back (or ask the computer's login, the first time).
    const refocus = () => {
      input?.focus()
      askOnce()
    }
    askOnce()
    window.addEventListener('focus', refocus)
    return () => {
      others.disconnect()
      clearInterval(t)
      window.removeEventListener('focus', refocus)
      dialog?.close()
    }
  })

  async function unlock(e: SubmitEvent) {
    e.preventDefault()
    if (!password || busy || wait > 0) return
    busy = true
    error = await appLock.unlock(password)
    busy = false
    password = ''
    if (error) input?.focus()
  }

  const system = $derived(appLock.status.options.systemUnlock ? appLock.status.system : '')
  // The computer's login is the default: the lock screen asks for it once by itself, when TuxShell has the focus
  // (not while nobody is there to answer). Cancelling it leaves the password and the button.
  const preferSystem = $derived(!!system && appLock.status.options.preferSystem)
  let asked = false
  function askOnce() {
    if (asked || !preferSystem || !document.hasFocus()) return
    asked = true
    void unlockWithSystem()
  }

  async function unlockWithSystem() {
    if (busy) return
    busy = true
    error = await appLock.unlockWithSystem()
    busy = false
    if (error) input?.focus()
  }

  const wc = 'no-drag grid size-[30px] place-items-center rounded-[10px] bg-hop text-muted transition-colors hover:text-fg'
</script>

{#snippet systemButton(main: boolean)}
  <button
    type="button"
    class="h-[42px] rounded-[13px] px-4 text-sm font-semibold disabled:opacity-50 {main
      ? 'bg-accent text-on-accent hover:bg-accent/90'
      : 'border border-strong bg-panel hover:bg-raised'}"
    disabled={busy}
    onclick={unlockWithSystem}>{system === 'touchid' ? 'Use Touch ID' : "Use the computer's login"}</button
  >
{/snippet}

<!-- Esc can't close it; if anything closes it anyway while locked, it opens again. -->
<dialog
  bind:this={dialog}
  class="m-0 flex size-full max-h-none max-w-none flex-col border-0 bg-ground p-0 text-fg backdrop:bg-ground"
  aria-labelledby="{id}-title"
  oncancel={(e) => e.preventDefault()}
  onclose={() => {
    if (appLock.locked && dialog && !dialog.open) raise()
  }}
>
  <div class="drag flex h-12 shrink-0 items-center justify-end gap-1.5 px-2.5">
    {#if !isMac}
      <button class={wc} aria-label="Minimize" onclick={() => Window.Minimise()}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M2 5h6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
      </button>
      <button class={wc} aria-label="Maximize or restore" onclick={() => Window.ToggleMaximise()}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><rect x="2" y="2" width="6" height="6" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.4" /></svg>
      </button>
    {/if}
  </div>
  <div class="grid flex-1 place-items-center p-6 pb-20">
    <form class="grid w-full max-w-sm gap-4 rounded-2xl border border-line bg-panel p-7 text-center" onsubmit={unlock}>
      <div class="grid justify-items-center gap-3">
        <Logo size={48} />
        <h1 id="{id}-title" class="flex items-center gap-2 text-lg font-bold"><Icon name="lock" size={17} /> TuxShell is locked</h1>
        <p class="text-sm text-muted">
          {preferSystem
            ? `Confirm it's you with ${system === 'touchid' ? 'Touch ID' : "the computer's login"}, or type the app lock password.`
            : 'Type the app lock password.'} Your open sessions keep running.
        </p>
      </div>
      {#if preferSystem}{@render systemButton(true)}{/if}
      <label class="grid gap-1.5 text-left text-xs font-medium text-muted"
        >Password
        <input
          bind:this={input}
          class="h-[42px] rounded-xl border border-line bg-ground px-3 text-sm text-fg focus:border-accent focus:outline-none"
          type="password"
          autocomplete="current-password"
          bind:value={password}
          disabled={wait > 0}
          aria-invalid={error ? 'true' : undefined}
          aria-describedby="{id}-msg"
        />
      </label>
      <p id="{id}-msg" class="min-h-5 text-sm {error ? 'text-danger-text' : 'text-subtle'}" role="status" aria-live="polite">
        {#if wait > 0}Too many wrong passwords. Try again in {wait} s.{:else}{error}{/if}
      </p>
      <button
        type="submit"
        class="h-[42px] rounded-[13px] px-[18px] text-sm font-bold disabled:opacity-50 {preferSystem
          ? 'border border-strong bg-panel hover:bg-raised'
          : 'bg-accent text-on-accent hover:bg-accent/90'}"
        disabled={busy || !password || wait > 0}>{busy ? 'Checking…' : 'Unlock'}</button
      >
      {#if system && !preferSystem}{@render systemButton(false)}{/if}
      <p class="text-xs leading-relaxed text-subtle">
        Forgot it? Quit TuxShell and delete <span class="font-mono">applock.json</span> from its settings folder; the lock turns off.
      </p>
    </form>
  </div>
</dialog>
