<script lang="ts">
  // A part of a menu that opens in place ("Sort", "List options"). It is a menu item that expands a group, not a
  // <details>: a menu may only hold menu items and groups, and screen readers lose their place otherwise.
  import type { ComponentProps, Snippet } from 'svelte';
  import Icon from './Icon.svelte';

  let { label, icon, children }: { label: string; icon: ComponentProps<typeof Icon>['name']; children: Snippet } = $props();
  let open = $state(false);
</script>

<div class="menu-sub" class:open>
  <button type="button" role="menuitem" class="menu-sub-head" aria-expanded={open} onclick={() => (open = !open)}><Icon name={icon} />{label}</button>
  <div class="menu-sub-body" role="group" aria-label={label} hidden={!open}>
    {@render children()}
  </div>
</div>
