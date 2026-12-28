<script lang="ts">
  import { arrivals, teams } from '../teams.svelte'
  import Icon from './Icon.svelte'

  // Says that teammates shared hosts. It stays until the user looks at them or closes it.
  let { onShow }: { onShow: (vaultId: string) => void } = $props()

  const from = (accounts: string[]) => {
    const emails = [...new Set(accounts.map((a) => teams.email(a)).filter(Boolean))]
    return emails.length === 1 ? ` · from ${emails[0]}` : ''
  }
</script>

{#each arrivals.list as a (a.vault.id)}
  <div class="pointer-events-auto flex w-[min(520px,90vw)] items-center gap-3 rounded-xl border border-accent/50 bg-raised px-4 py-3 text-fg shadow-2xl">
    <span class="shrink-0 text-accent-text"><Icon name="users" size={17} /></span>
    <p class="min-w-0 flex-1 text-[13px]">
      <span class="block truncate font-semibold">{a.hosts.length} new {a.hosts.length === 1 ? 'host' : 'hosts'} in {a.vault.name} · {a.vault.teamName}</span>
      <span class="block truncate text-xs text-muted">{a.hosts.map((h) => h.name).slice(0, 4).join(', ')}{a.hosts.length > 4 ? ` and ${a.hosts.length - 4} more` : ''}{from(a.hosts.map((h) => h.changedBy))}</span>
    </p>
    <button class="shrink-0 rounded-lg bg-accent px-3 py-1.5 text-[13px] font-semibold text-on-accent hover:bg-accent/90" onclick={() => onShow(a.vault.id)}>Show</button>
    <button class="grid size-7 shrink-0 place-items-center rounded-md text-subtle hover:bg-line hover:text-fg" aria-label="Dismiss" onclick={() => void arrivals.seen(a.vault.id)}>
      <Icon name="x" size={13} />
    </button>
  </div>
{/each}
