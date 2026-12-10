<script lang="ts">
  import { onMount } from 'svelte'
  import { Clipboard } from '@wailsio/runtime'
  import * as Keygen from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/keygen/service'
  import type { Key, KeyType } from '../../../bindings/github.com/vgrigolaia/tuxshell/internal/keygen/models'
  import Icon from './Icon.svelte'

  interface Props {
    onClose: () => void
    /** Called with the new key; the dialog stays open to show it. */
    onCreated?: (key: Key) => void
    /** Label of the button that closes the dialog after a key was made. */
    doneLabel?: string
    /** Offers "Add to server…" for the new key (closes this dialog first). */
    onAddToServer?: (key: Key) => void
  }
  let { onClose, onCreated, doneLabel = 'Done', onAddToServer }: Props = $props()

  let dialog: HTMLDialogElement
  const id = $props.id()
  let types = $state<KeyType[]>([])
  let type = $state('ed25519')
  let name = $state('id_ed25519')
  let nameTouched = $state(false)
  let comment = $state('')
  let passphrase = $state('')
  let repeat = $state('')
  let pin = $state('')
  let busy = $state(false)
  let error = $state('')
  let made = $state<Key | null>(null)
  let copied = $state(false)

  const chosen = $derived(types.find((t) => t.id === type))
  const mismatch = $derived(repeat !== '' && passphrase !== repeat)

  onMount(() => {
    dialog.showModal()
    Keygen.Types()
      .then((t) => (types = t ?? []))
      .catch((e) => (error = e instanceof Error ? e.message : String(e)))
  })

  function pick(t: KeyType) {
    type = t.id
    if (!nameTouched) name = t.defaultName
  }

  async function generate(e: SubmitEvent) {
    e.preventDefault()
    if (passphrase !== repeat) {
      error = 'The two passphrases are different.'
      return
    }
    busy = true
    error = ''
    try {
      made = await Keygen.Generate({ type, name: name.trim(), comment: comment.trim(), passphrase, pin })
      // Don't keep secrets around longer than needed.
      passphrase = repeat = pin = ''
      onCreated?.(made)
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      busy = false
    }
  }

  async function copy() {
    if (!made) return
    await Clipboard.SetText(made.publicKey)
    copied = true
    setTimeout(() => (copied = false), 1500)
  }

  const input = 'w-full rounded-lg border border-line bg-ground px-3 py-2 text-[13px] text-fg focus:border-accent focus:outline-none'
  const label = 'mb-1 block text-xs text-muted'
</script>

<dialog
  bind:this={dialog}
  aria-labelledby="{id}-title"
  class="m-auto w-[520px] max-w-[95vw] rounded-2xl border border-line bg-panel p-5 text-fg shadow-2xl backdrop:bg-black/60"
  onclose={onClose}
>
  <h2 id="{id}-title" class="font-display text-[15px] font-semibold">{made ? 'Key created' : 'Generate an SSH key'}</h2>

  {#if made}
    <dl class="mt-4 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1.5 text-[13px]">
      <dt class="text-muted">Private key</dt>
      <dd class="font-mono text-xs break-all">{made.path}</dd>
      <dt class="text-muted">Fingerprint</dt>
      <dd class="font-mono text-xs break-all">{made.fingerprint}</dd>
    </dl>
    <label class="{label} mt-4" for="{id}-pub">Public key: put it in the server's ~/.ssh/authorized_keys</label>
    <textarea id="{id}-pub" readonly rows="4" class="{input} resize-none font-mono text-[11px] break-all">{made.publicKey}</textarea>
    <p class="mt-2 text-xs text-subtle">
      The private key never leaves this computer. Give only the public key to servers{made.postQuantum ? '; this post-quantum key works only on servers with a new OpenSSH; TuxShell allows its type for the hosts that use it' : ''}.
    </p>
    <div class="mt-5 flex justify-end gap-2">
      <button type="button" class="flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-[13px] text-muted hover:bg-raised hover:text-fg" onclick={copy}>
        <Icon name={copied ? 'check' : 'copy'} size={14} />{copied ? 'Copied' : 'Copy public key'}
      </button>
      {#if onAddToServer}
        <button
          type="button"
          class="flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-[13px] text-muted hover:bg-raised hover:text-fg"
          onclick={() => {
            const k = made!
            dialog.close()
            onAddToServer(k)
          }}><Icon name="server" size={14} />Add to server…</button
        >
      {/if}
      <button type="button" class="rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-on-accent hover:bg-accent/90" onclick={() => dialog.close()}>{doneLabel}</button>
    </div>
  {:else}
    <form onsubmit={generate}>
      <fieldset class="mt-4">
        <legend class={label}>Type</legend>
        <div class="flex flex-col gap-1.5">
          {#each types as t (t.id)}
            <label class="flex cursor-pointer items-start gap-2.5 rounded-lg border px-3 py-2 text-[13px] {type === t.id ? 'border-accent bg-accent/10' : 'border-line hover:bg-raised'}">
              <input type="radio" class="mt-0.5 accent-accent" name="{id}-type" value={t.id} checked={type === t.id} onchange={() => pick(t)} />
              <span>
                {t.label}
                {#if t.postQuantum}<span class="ml-1 rounded bg-accent/15 px-1.5 py-0.5 text-[11px] text-accent-text">post-quantum</span>{/if}
                <span class="mt-0.5 block text-xs text-subtle">{t.note}</span>
              </span>
            </label>
          {:else}
            {#if !error}<p class="text-xs text-muted">Checking what your OpenSSH can make…</p>{/if}
          {/each}
        </div>
      </fieldset>

      <div class="mt-4 grid grid-cols-2 gap-3">
        <div>
          <label class={label} for="{id}-name">File name in ~/.ssh</label>
          <input id="{id}-name" class="{input} font-mono text-xs" bind:value={name} oninput={() => (nameTouched = true)} autocomplete="off" spellcheck="false" required />
        </div>
        <div>
          <label class={label} for="{id}-comment">Comment (optional)</label>
          <input id="{id}-comment" class={input} bind:value={comment} placeholder="you@this-computer" autocomplete="off" spellcheck="false" />
        </div>
        <div>
          <label class={label} for="{id}-pass">Passphrase (recommended)</label>
          <input id="{id}-pass" type="password" class={input} bind:value={passphrase} autocomplete="new-password" />
        </div>
        <div>
          <label class={label} for="{id}-repeat">Repeat passphrase</label>
          <input id="{id}-repeat" type="password" class={input} bind:value={repeat} autocomplete="new-password" aria-invalid={mismatch} />
        </div>
        {#if chosen?.securityKey}
          <div>
            <label class={label} for="{id}-pin">Security key PIN (if it has one)</label>
            <input id="{id}-pin" type="password" class={input} bind:value={pin} autocomplete="off" />
          </div>
        {/if}
      </div>
      <p class="mt-2 text-xs text-subtle">
        {#if passphrase === ''}Without a passphrase, anyone who copies the file can use the key.{:else}The passphrase locks the key file; your ssh agent can remember it.{/if}
        It's typed into ssh-keygen directly and never stored by TuxShell.
      </p>
      {#if chosen?.securityKey && busy}<p role="status" class="mt-2 text-xs text-accent-text">Touch your security key when it blinks.</p>{/if}
      {#if mismatch}<p role="alert" class="mt-2 text-xs text-warning">The two passphrases are different.</p>{/if}
      {#if error}<p role="alert" class="mt-2 text-xs text-warning">{error}</p>{/if}

      <div class="mt-5 flex justify-end gap-2">
        <button type="button" class="rounded-lg px-3 py-1.5 text-[13px] text-muted hover:bg-raised hover:text-fg" onclick={() => dialog.close()}>Cancel</button>
        <button type="submit" class="rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-on-accent hover:bg-accent/90 disabled:opacity-50" disabled={busy || mismatch || !types.length}>
          {busy ? 'Generating…' : 'Generate'}
        </button>
      </div>
    </form>
  {/if}
</dialog>
