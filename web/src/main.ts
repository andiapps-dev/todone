import { mount } from 'svelte';
import './app.css';
import App from './App.svelte';
import { app } from './app.svelte';
import { install } from './lib/install.svelte';
import { POLL_EVERY_MS, hasUnsentText, reloadSoon, shouldCheck, updateAction } from './lib/updates';
import { applyTheme, getTheme } from './lib/theme';
import { hideVoiceCover, showVoiceCover } from './lib/voicecover';

applyTheme(getTheme()); // before anything is drawn, so there is no flash of the wrong look

// A page reloaded to revive Safari's microphone starts under a steady screen, not a flash of the app booting.
try {
  if (sessionStorage.getItem('todone.voice.resume') !== null) {
    showVoiceCover();
    setTimeout(hideVoiceCover, 6000); // never stay if the panel does not come up (signed out, offline)
  }
} catch {
  /* no session storage: no cover */
}

mount(App, { target: document.getElementById('app')! });
void app.init();
install.init();

if ('serviceWorker' in navigator && import.meta.env.PROD) {
  const hadController = !!navigator.serviceWorker.controller;
  const loadedAt = Date.now();
  let lastCheck: number | null = null;
  let registration: ServiceWorkerRegistration | undefined;

  // The browser only looks for a new version when a page is opened fresh (or about
  // once a day). A phone app that is resumed instead can stay old for days, so ask
  // ourselves: when the app comes to the front, when the network returns, and now
  // and then while it stays open.
  const check = (force = false): void => {
    if (!registration || (!force && !shouldCheck(Date.now(), lastCheck))) return;
    lastCheck = Date.now();
    registration.update().catch(() => {
      /* offline: try again next time */
    });
  };

  navigator.serviceWorker
    .register('/sw.js')
    .then((r) => {
      registration = r;
      check(true);
    })
    .catch(() => {
      /* offline support is a bonus; the app still works online */
    });
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) check();
  });
  window.addEventListener('online', () => check());
  setInterval(() => {
    if (!document.hidden) check();
  }, POLL_EVERY_MS);

  navigator.serviceWorker.addEventListener('controllerchange', () => {
    // The very first install also "changes" the controller; only announce real updates.
    if (!hadController) return;
    const typing = document.activeElement instanceof HTMLInputElement || document.activeElement instanceof HTMLTextAreaElement;
    const action = updateAction({ hidden: document.hidden, sinceLoadMs: Date.now() - loadedAt, pending: app.engine?.status.pending ?? 0, typing });
    if (action === 'reload') {
      location.reload();
      return;
    }
    // The page in memory is still the old version. Edits are saved on the device
    // before anything else, so reloading never loses work: say so, then reload by
    // ourselves a moment later (sooner if they look away). Only words typed into a
    // box and not yet sent hold it back, because a reload would lose those.
    app.updateReady = true;
    reloadSoon(
      () => location.reload(),
      () => !document.hidden && hasUnsentText(document.activeElement),
      (held) => (app.updateHeld = held),
    );
    document.addEventListener('visibilitychange', () => {
      if (document.hidden) location.reload();
    });
  });
}
