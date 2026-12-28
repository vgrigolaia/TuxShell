<script lang="ts">
  // The code two people compare before one is let into a team. Shown in groups, so it's easy to read out.
  let { code }: { code: string } = $props()
  const groups = $derived(code.replace(/\s/g, '').match(/.{1,5}/g) ?? [])
</script>

<p class="mt-3 flex w-fit flex-wrap gap-x-4 gap-y-1 rounded-xl border border-line bg-panel px-4 py-2.5 font-mono text-lg font-semibold tracking-wider" aria-label="Safety code {groups.join(' ')}">
  {#each groups as g, i (i)}<span>{g}</span>{/each}
</p>
