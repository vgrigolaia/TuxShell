<script lang="ts">
  import { onMount } from 'svelte'
  import { Window } from '@wailsio/runtime'
  import { isMac } from '../platform'
  import { appLock, defaultLockOptions, systemLoginName } from '../applock.svelte'
  import Logo from './Logo.svelte'

  // Offers the app lock at a new install's first start, over the whole window. It closes only with an answer.
  let { onDone }: { onDone: () => void } = $props()

  const id = $props.id()
  let password = $state('')
  let again = $state('')
  let useSystem = $state(false)
  let error = $state('')
  let busy = $state(false)
  let input = $state<HTMLInputElement>()
  let dialog = $state<HTMLDialogElement>()

  const system = $derived(appLock.status.system)

  let mounted = false
  function show() {
    if (!mounted || !dialog || dialog.open) return
    dialog.showModal()
    input?.focus()
  }
  onMount(() => {
    mounted = true
    show()
    return () => {
      mounted = false
      dialog?.close()
    }
  })

  async function turnOn(e: SubmitEvent) {
    e.preventDefault()
    if (busy) return
    if (password !== again) {
      error = "The passwords don't match."
      return
    }
    busy = true
    const done = onDone // turning it on already takes this window away
    const own = useSystem && !!system
    error = await appLock.enable(password, { ...defaultLockOptions, systemUnlock: own, preferSystem: own })
    busy = false
    if (!error) done()
  }

  const wc = 'no-drag grid size-[30px] place-items-center rounded-[10px] bg-hop text-muted transition-colors hover:text-fg'
  const label = 'grid gap-1.5 text-xs font-medium text-muted'
  const field = 'h-[42px] w-full rounded-xl border border-line bg-ground px-3 text-sm text-fg focus:border-accent focus:outline-none'
</script>

<!-- Esc doesn't answer it; if anything closes it anyway, it opens again. -->
<dialog
  bind:this={dialog}
  class="m-0 size-full max-h-none max-w-none flex-col border-0 bg-ground p-0 text-fg backdrop:bg-ground open:flex"
  aria-labelledby="{id}-title"
  aria-describedby="{id}-about"
  oncancel={(e) => e.preventDefault()}
  onclose={show}
>
  <div class="drag flex h-12 shrink-0 items-center justify-end gap-1.5 px-2.5">
    {#if !isMac}
      <button class={wc} aria-label="Minimize" onclick={() => Window.Minimise()}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M2 5h6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
      </button>
      <button class={wc} aria-label="Maximize or restore" onclick={() => Window.ToggleMaximise()}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><rect x="2" y="2" width="6" height="6" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.4" /></svg>
      </button>
      <button class="{wc} bg-close text-close-ink hover:bg-danger hover:text-white" aria-label="Close window" onclick={() => Window.Close()}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M2 2l6 6M8 2l-6 6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg>
      </button>
    {/if}
  </div>
  <div class="grid min-h-0 flex-auto overflow-y-auto p-6">
    <form class="m-auto grid w-full max-w-md gap-4 rounded-2xl border border-line bg-panel p-7" onsubmit={turnOn}>
      <div class="grid justify-items-center gap-3 text-center">
        <Logo size={48} />
        <h1 id="{id}-title" class="text-lg font-bold">Protect TuxShell with a password?</h1>
        <p id="{id}-about" class="text-sm leading-relaxed text-muted">
          The app lock keeps out someone at your unlocked computer. TuxShell locks after 30 minutes without use and when the
          screen locks, and asks once after each computer login. Open sessions keep running.
        </p>
      </div>
      <div class="grid gap-3 sm:grid-cols-2">
        <label class={label}
          >Lock password
          <input bind:this={input} class={field} type="password" autocomplete="new-password" required minlength="6" bind:value={password} />
        </label>
        <label class={label}
          >Type it again
          <input class={field} type="password" autocomplete="new-password" required bind:value={again} />
        </label>
      </div>
      {#if system}
        <label class="flex items-start gap-2.5 text-[13px]">
          <input type="checkbox" class="mt-0.5 accent-accent" bind:checked={useSystem} />
          <span>
            Unlock with {systemLoginName(system)}
            <span class="mt-0.5 block text-xs text-subtle">The lock password still works.</span>
          </span>
        </label>
      {/if}
      {#if error}<p class="text-sm text-danger-text" role="alert">{error}</p>{/if}
      <div class="grid gap-2 sm:grid-cols-2">
        <button type="button" class="h-[42px] rounded-[13px] border border-strong bg-panel px-4 text-sm font-semibold hover:bg-raised disabled:opacity-50" disabled={busy} onclick={onDone}
          >Skip for now</button
        >
        <button type="submit" class="h-[42px] rounded-[13px] bg-accent px-4 text-sm font-bold text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={busy}
          >{busy ? 'Turning on…' : 'Turn on'}</button
        >
      </div>
      <p class="text-center text-xs leading-relaxed text-subtle">
        You can turn it on, change it or turn it off later in Preferences → Security. It doesn't encrypt your hosts.
      </p>
    </form>
  </div>
</dialog>
