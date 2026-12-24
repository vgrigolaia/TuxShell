<script lang="ts">
  import { onMount } from 'svelte'
  import App from './App.svelte'
  import LockScreen from './lib/components/LockScreen.svelte'
  import { appLock } from './lib/applock.svelte'

  // The app starts only after the first unlock (when TuxShell opens locked), so no host, layout or session is
  // loaded before the password. Locked later, it stays mounted (sessions keep running) under the lock screen.
  let started = $state(false)
  $effect(() => {
    if (appLock.ready && !appLock.locked) started = true
  })

  onMount(() => {
    let off: (() => void) | undefined
    void appLock.start().then((f) => (off = f))
    return () => off?.()
  })
</script>

{#if started}
  <div class="contents" inert={appLock.locked} aria-hidden={appLock.locked ? 'true' : undefined}>
    <App />
  </div>
{/if}
{#if appLock.ready && appLock.locked}
  <LockScreen />
{/if}
