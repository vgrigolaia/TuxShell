<script lang="ts">
  import { onMount } from 'svelte'
  import * as Keygen from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/keygen/service'
  import type { Key, ServerResult } from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/keygen/models'
  import type { Location } from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/files/models'
  import { workspace } from '../workspace.svelte'
  import { hostStore, sshHostId } from '../hosts.svelte'

  interface Props {
    sshKey: Key
    onClose: () => void
  }
  let { sshKey: key, onClose }: Props = $props()

  let dialog: HTMLDialogElement
  const id = $props.id()

  // Servers with a terminal open now: the key is added over that connection,
  // so password logins work too.
  const servers = $derived.by(() => {
    const seen = new Map<string, { loc: Location; label: string }>()
    for (const p of workspace.panes) {
      if (p.exited || !p.session) continue
      let loc: Location, label: string
      const ssh = sshHostId(p.source)
      if (ssh) {
        loc = { kind: 'host', hostId: ssh, user: p.loginUser, target: '' }
        label = (hostStore.get(ssh)?.name ?? p.title) + (p.loginUser ? ` (as ${p.loginUser})` : '')
      } else if (p.source.kind === 'target') {
        loc = { kind: 'target', hostId: 0, user: '', target: p.source.target }
        label = p.source.target
      } else continue
      const k = `${loc.kind}:${loc.hostId}:${loc.user}:${loc.target}`
      if (!seen.has(k)) seen.set(k, { loc, label })
    }
    return [...seen.entries()].map(([k, v]) => ({ k, ...v }))
  })

  let chosen = $state('')
  const server = $derived(servers.find((s) => s.k === chosen) ?? servers[0])
  let busy = $state<'' | 'add' | 'test'>('')
  let result = $state<(ServerResult & { kind: 'add' | 'test' }) | null>(null)
  let error = $state('')

  onMount(() => dialog.showModal())

  async function run(kind: 'add' | 'test') {
    if (!server) return
    busy = kind
    error = ''
    result = null
    try {
      const r = kind === 'add' ? await Keygen.AddToServer(server.loc, key.path) : await Keygen.TestKey(server.loc, key.path)
      result = { ...r, kind }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    } finally {
      busy = ''
    }
  }
</script>

<dialog
  bind:this={dialog}
  aria-labelledby="{id}-title"
  class="m-auto w-[480px] max-w-[95vw] rounded-2xl border border-line bg-panel p-5 text-fg shadow-2xl backdrop:bg-black/60"
  onclose={onClose}
>
  <h2 id="{id}-title" class="font-display text-[15px] font-semibold">Add key to a server</h2>
  <p class="mt-1 truncate font-mono text-xs text-muted">{key.path}{key.postQuantum ? ' · post-quantum' : ''}</p>

  {#if servers.length === 0}
    <p class="mt-4 text-[13px] text-muted">Open a terminal to the server first. TuxShell adds the key over that connection, so it works even if you log in there with a password.</p>
  {:else}
    <fieldset class="mt-4">
      <legend class="mb-1 block text-xs text-muted">Server (with a terminal open)</legend>
      <div class="flex max-h-52 flex-col gap-1.5 overflow-y-auto">
        {#each servers as s (s.k)}
          <label class="flex cursor-pointer items-center gap-2.5 rounded-lg border px-3 py-2 text-[13px] {server?.k === s.k ? 'border-accent bg-accent/10' : 'border-line hover:bg-raised'}">
            <input
              type="radio"
              class="accent-accent"
              name="{id}-server"
              checked={server?.k === s.k}
              onchange={() => {
                chosen = s.k
                result = null
                error = ''
              }}
            />
            {s.label}
          </label>
        {/each}
      </div>
    </fieldset>
    <p class="mt-3 text-xs text-subtle">
      <span class="font-medium text-muted">Add key</span> appends the public key to ~/.ssh/authorized_keys on the server (only if it isn't there yet).
      <span class="font-medium text-muted">Test login</span> opens a separate connection that offers only this key, to see whether the server accepts it.
    </p>
  {/if}

  {#if result}
    <p role="status" class="mt-3 rounded-lg border px-3 py-2 text-xs {result.ok ? 'border-success/40 bg-success/10 text-fg' : 'border-warning/40 bg-warning/10 text-fg'}">
      {result.ok ? '✓ ' : ''}{result.message}
      {#if result.kind === 'add' && result.ok}<span class="mt-1 block text-subtle">Use Test login to check that the server accepts it.</span>{/if}
    </p>
  {/if}
  {#if error}<p role="alert" class="mt-3 text-xs text-warning">{error}</p>{/if}

  <div class="mt-5 flex justify-end gap-2">
    <button type="button" class="rounded-lg px-3 py-1.5 text-[13px] text-muted hover:bg-raised hover:text-fg" onclick={() => dialog.close()}>Close</button>
    {#if servers.length}
      <button
        type="button"
        class="rounded-lg border border-line px-3 py-1.5 text-[13px] hover:bg-raised disabled:opacity-50"
        disabled={!!busy}
        onclick={() => run('test')}>{busy === 'test' ? 'Testing…' : 'Test login'}</button
      >
      <button
        type="button"
        class="rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-on-accent hover:bg-accent/90 disabled:opacity-50"
        disabled={!!busy}
        onclick={() => run('add')}>{busy === 'add' ? 'Adding…' : 'Add key'}</button
      >
    {/if}
  </div>
</dialog>
