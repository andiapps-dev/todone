<script lang="ts">
  // The keyboard shortcuts, for the "?" sheet and the Help page.
  import { ROW_SHORTCUTS } from '../lib/rowkeys';
  import { SHORTCUTS } from '../lib/shortcuts';
</script>

<dl class="shortcuts">
  {#each SHORTCUTS as s (s.keys)}<dt><kbd>{s.keys}</kbd></dt><dd>{s.what}</dd>{/each}
</dl>
<h3>On the task you are on</h3>
<dl class="shortcuts">
  {#each ROW_SHORTCUTS as s (s.keys)}<dt><kbd>{s.keys}</kbd></dt><dd>{s.what}</dd>{/each}
</dl>
