<script lang="ts">
  // Change my own password. Only offered when this server keeps passwords itself (see Me.local). Changing it signs
  // every other device out, and this one stays signed in.
  import { app } from '../app.svelte';

  let current = $state('');
  let next = $state('');
  let again = $state('');
  let busy = $state(false);
  let error = $state('');
  let done = $state(false);

  async function save(ev: SubmitEvent): Promise<void> {
    ev.preventDefault();
    error = '';
    done = false;
    if (next !== again) {
      error = 'The two new passwords are different.';
      return;
    }
    busy = true;
    try {
      await app.api!.changePassword(current, next);
      current = next = again = '';
      done = true;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<section class="card stack-left" aria-label="Password">
  <h2>Password</h2>
  <form class="stack-left" onsubmit={save}>
    <input type="text" autocomplete="username" value={app.user?.username ?? ''} hidden readonly />
    <label class="notes-label" for="pw-current">Current password</label>
    <input class="pref-input" id="pw-current" type="password" autocomplete="current-password" bind:value={current} required />
    <label class="notes-label" for="pw-new">New password</label>
    <input class="pref-input" id="pw-new" type="password" autocomplete="new-password" bind:value={next} minlength="10" required />
    <label class="notes-label" for="pw-again">New password again</label>
    <input class="pref-input" id="pw-again" type="password" autocomplete="new-password" bind:value={again} minlength="10" required />
    <p class="dim small">At least 10 characters. Your other devices are signed out, and your access keys and connection codes stop working, when you change it.</p>
    {#if error}<p class="bad" role="alert">{error}</p>{/if}
    {#if done}<p role="status">Password changed.</p>{/if}
    <button class="btn primary" type="submit" disabled={busy}>Change password</button>
  </form>
</section>
