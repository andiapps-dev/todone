<script lang="ts">
  import { app } from '../app.svelte';
  import { install } from '../lib/install.svelte';
  import { getTheme, setTheme, type Theme } from '../lib/theme';
  import AvatarSetting from './AvatarSetting.svelte';
  import DaySettings from './DaySettings.svelte';
  import DeviceSettings from './DeviceSettings.svelte';
  import PasswordSetting from './PasswordSetting.svelte';
  import ShareDefault from './ShareDefault.svelte';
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

  // Settings are grouped so there is no long list: about you, about this device, and the apps that connect to ToDone.
  // Every group stays on the page (only hidden), so what one needs from another keeps working.
  type Tab = 'you' | 'device' | 'apps';
  const TABS: [Tab, string][] = [['you', 'You'], ['device', 'This device'], ['apps', 'Apps']];
  let tab = $state<Tab>('you');
  let deviceOff = $state(false);
  /** Open the group the address names (the old Notifications and sharing addresses). */
  $effect(() => {
    if (section) tab = section === 'device' ? 'device' : 'apps';
  });
</script>

<TopBar title="Settings" back="#/" />

<div class="tabs" role="tablist" aria-label="Settings">
  {#each TABS as [id, label] (id)}
    <button class="tab" class:on={tab === id} role="tab" aria-selected={tab === id} onclick={() => (tab = id)}>{label}</button>
  {/each}
</div>

<div class="settings">
  <div role="tabpanel" aria-label="You" hidden={tab !== 'you'}>
    <AvatarSetting />
    <DaySettings {deviceOff} />
    {#if app.user?.local}<PasswordSetting />{/if}
  </div>

  <div role="tabpanel" aria-label="This device" hidden={tab !== 'device'}>
    <section class="card stack-left" aria-label="Install ToDone">
      <h2>Install ToDone</h2>
      {#if install.isInstalled}
        <p class="dim">ToDone is installed on this device.</p>
      {:else if install.canOfferInstall}
        <p class="dim">Put ToDone on your Home Screen or desktop. It opens like an app, and on an iPhone reminders need it.</p>
        <button class="btn primary" onclick={() => void install.start()}>{install.canPrompt ? 'Install' : 'Show me how'}</button>
      {:else}
        <p class="dim">This browser has no way to install ToDone.</p>
      {/if}
    </section>

    <DeviceSettings onstate={(on) => (deviceOff = !on)} />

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
  </div>

  <div role="tabpanel" aria-label="Apps" hidden={tab !== 'apps'}>
    <section class="card stack-left" aria-label="Connected apps">
      <h2>Connected apps</h2>
      <p class="dim">Browser extension, Android voice app and API access.</p>
      <a class="btn primary" href="#/connect">Manage integrations</a>
      {#if app.user}<ShareDefault />{/if}
    </section>
  </div>
</div>
