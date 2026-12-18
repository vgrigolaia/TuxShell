<script lang="ts">
  import { onMount } from 'svelte'
  import { Clipboard } from '@wailsio/runtime'
  import * as Keygen from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/keygen/service'
  import type { Key } from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/keygen/models'
  import Icon from './Icon.svelte'
  import KeyGenerator from './KeyGenerator.svelte'
  import KeyToServer from './KeyToServer.svelte'

  const id = $props.id()
  let keys = $state<Key[] | null>(null)
  let error = $state('')
  let generating = $state(false)
  let copied = $state('')
  let adding = $state<Key | null>(null)

  async function load() {
    try {
      keys = (await Keygen.List()) ?? []
      error = ''
    } catch (e) {
      error = e instanceof Error ? e.message : String(e)
    }
  }
  onMount(load)

  async function copy(k: Key) {
    await Clipboard.SetText(k.publicKey)
    copied = k.path
    setTimeout(() => (copied = ''), 1500)
  }

  const short = (t: string) => t.replace(/^ssh-/, '').replace(/@openssh\.com$/, '')
</script>

<section aria-labelledby="{id}-keys" class="mt-6 border-t border-line pt-5">
  <div class="flex items-center justify-between gap-3">
    <h4 id="{id}-keys" class="text-[13px] font-medium">SSH keys</h4>
    <button class="h-8 rounded-[9px] bg-accent px-3.5 text-[12.5px] font-semibold text-on-accent hover:bg-accent/90" onclick={() => (generating = true)}>Generate key…</button>
  </div>

  <div class="mt-3 rounded-lg border border-line bg-ground px-3 py-2.5 text-xs leading-relaxed text-muted">
    <p><span class="font-medium text-fg">Key pair:</span> the private key stays in ~/.ssh on this computer; you put the public key on a server (in ~/.ssh/authorized_keys) to log in without a password.</p>
    <p class="mt-1.5">
      <span class="font-medium text-fg">Post-quantum:</span> when this computer and the server both run OpenSSH 9.0 or newer, the connection is already protected
      against “record now, decrypt later” by a post-quantum key exchange (ML-KEM since OpenSSH 10, sntrup761 before), whatever key you use. A post-quantum key (ML-DSA) also protects the login itself, but only servers with a new OpenSSH accept it — keep an Ed25519
      key for the others. TuxShell turns post-quantum keys on for the hosts that use them; to use one outside TuxShell, add
      <span class="font-mono">PubkeyAcceptedAlgorithms +ssh-mldsa44-ed25519</span> to ~/.ssh/config.
    </p>
  </div>

  {#if error}<p role="alert" class="mt-2 text-xs text-warning">{error}</p>{/if}
  {#if keys}
    {#if keys.length === 0}
      <p class="mt-3 text-xs text-muted">No keys in ~/.ssh yet.</p>
    {:else}
      <ul class="mt-3 flex flex-col gap-1.5" aria-label="Keys in ~/.ssh">
        {#each keys as k (k.path)}
          <li class="flex items-center gap-3 rounded-lg border border-line px-3 py-2 text-[13px]">
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-1.5">
                <span class="truncate font-mono text-xs">{k.path}</span>
                <span class="rounded bg-raised px-1.5 py-0.5 text-[11px] text-muted">{short(k.type)}</span>
                {#if k.postQuantum}<span class="rounded bg-accent/15 px-1.5 py-0.5 text-[11px] text-accent-text">post-quantum</span>{/if}
              </div>
              <div class="mt-0.5 truncate font-mono text-[11px] text-subtle" title={k.fingerprint}>{k.fingerprint}{k.comment ? ` · ${k.comment}` : ''}</div>
            </div>
            <button
              class="flex shrink-0 items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs text-muted hover:bg-raised hover:text-fg"
              aria-label="Add {k.path} to a server"
              onclick={() => (adding = k)}><Icon name="server" size={13} />Add to server…</button
            >
            <button
              class="flex shrink-0 items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-xs text-muted hover:bg-raised hover:text-fg"
              aria-label="Copy the public key of {k.path}"
              onclick={() => copy(k)}><Icon name={copied === k.path ? 'check' : 'copy'} size={13} />{copied === k.path ? 'Copied' : 'Copy public key'}</button
            >
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

{#if generating}
  <KeyGenerator onClose={() => (generating = false)} onCreated={() => void load()} onAddToServer={(k) => (adding = k)} />
{/if}
{#if adding}
  <KeyToServer sshKey={adding} onClose={() => (adding = null)} />
{/if}
