<script lang="ts">
  import { app } from '../app.svelte';
  import { getTheme, setTheme, type Theme } from '../lib/theme';
  import DaySettings from './DaySettings.svelte';
  import DeviceSettings from './DeviceSettings.svelte';
  import ShareDefault from './ShareDefault.svelte';
  import SyncStatus from './SyncStatus.svelte';
  import TopBar from './TopBar.svelte';

  // Everything a person can set for themselves, in one place. What is about them (kept on the server) comes first,
  // then what is only about the device in their hand.
  let { section }: { section?: 'device' | 'sharing' } = $props();

  let theme = $state<Theme>(getTheme());
  const THEMES: [Theme, string][] = [['auto', 'Automatic'], ['light', 'Light'], ['dark', 'Dark']];
  function chooseTheme(t: Theme): void {
    theme = t;
    setTheme(t);
  }

  let page = $state<HTMLElement>();
  let deviceOff = $state(false);
  /** Bring the section the address names into view. */
  function show(): void {
    if (!section) return;
    const label = section === 'device' ? 'This device' : 'Saving into ToDone';
    page?.querySelector(`section[aria-label="${label}"]`)?.scrollIntoView?.({ block: 'start' });
  }
  $effect(show);
</script>

<TopBar title="Settings" back="#/">
  {#snippet actions()}<SyncStatus />{/snippet}
</TopBar>

<div class="settings" bind:this={page}>
  <DaySettings onready={show} {deviceOff} />
  <DeviceSettings onready={show} onstate={(on) => (deviceOff = !on)} />

  <section class="card stack-left" aria-label="Appearance">
    <h2>Appearance</h2>
    <div role="radiogroup" aria-label="Appearance">
      {#each THEMES as [t, label] (t)}
        <label class="share-choice">
          <input type="radio" name="theme" value={t} checked={theme === t} onchange={() => chooseTheme(t)} aria-label={label} />
          <span>{label}</span>
        </label>
      {/each}
    </div>
    <p class="dim small">Automatic follows this device.</p>
  </section>

  <section class="card stack-left" aria-label="Saving into ToDone">
    <h2>Saving into ToDone</h2>
    {#if app.user}<ShareDefault />{/if}
    <p class="small"><a href="#/connect">Save links &amp; connect apps</a></p>
  </section>
</div>
