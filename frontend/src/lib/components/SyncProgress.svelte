<script lang="ts">
  import { progressText, type SyncProgress } from '../cloudsync.svelte'

  // How far a sync is: a line with the numbers and, once the total is known, a bar.
  let { progress, where = '' }: { progress: SyncProgress; where?: string } = $props()
</script>

<div class="mt-1.5 max-w-[420px]">
  <p class="text-xs text-muted tabular-nums">{progressText(progress)}{where ? ` · ${where}` : ''}</p>
  <div
    role="progressbar"
    aria-label={progress.upload ? 'Uploading' : 'Downloading'}
    aria-valuemin={0}
    aria-valuemax={progress.total || undefined}
    aria-valuenow={progress.total ? progress.done : undefined}
    class="mt-1.5 h-1.5 overflow-hidden rounded-full bg-hop"
  >
    <div class="h-full rounded-full bg-accent {progress.total ? 'transition-[width] duration-150' : 'w-1/3 animate-pulse'}" style:width={progress.total ? `${(100 * progress.done) / progress.total}%` : undefined}></div>
  </div>
</div>
