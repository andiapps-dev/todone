<script lang="ts">
  import { app } from '../app.svelte';
  import Avatar from './Avatar.svelte';

  let busy = $state(false);
  let error = $state('');

  async function chosen(e: Event): Promise<void> {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // so choosing the same file again still counts
    if (!file) return;
    await run(() => app.setAvatar(file));
  }
  async function run(f: () => Promise<void>): Promise<void> {
    busy = true;
    error = '';
    try {
      await f();
    } catch (err) {
      error = (err as Error).message || 'That did not work. Try again.';
    } finally {
      busy = false;
    }
  }
</script>

<section class="card stack-left" aria-label="Your picture">
  <h2>Your picture</h2>
  <div class="avatar-setting">
    <span class="avatar-big" aria-hidden="true"><Avatar /></span>
    <div class="stack-left">
      <label class="btn" class:disabled={busy}>
        {app.user?.avatarV ? 'Change picture' : 'Choose a picture'}
        <input type="file" accept="image/*" disabled={busy} onchange={chosen} aria-label="Choose a picture" />
      </label>
      {#if app.user?.avatarV}
        <button class="btn ghost" disabled={busy} onclick={() => run(() => app.removeAvatar())}>Remove picture</button>
      {/if}
    </div>
  </div>
  <p class="dim small">Shown in the round button at the top right, on all your devices. Only you see it.</p>
  {#if error}<p class="small" style="color: var(--bad)" role="alert">{error}</p>{/if}
</section>
