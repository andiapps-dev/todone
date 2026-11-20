import { mount } from 'svelte';
import './app.css';
import App from './App.svelte';
import { app } from './app.svelte';
import { install } from './lib/install.svelte';
import { applyTheme, getTheme } from './lib/theme';

applyTheme(getTheme()); // before anything is drawn, so there is no flash of the wrong look

mount(App, { target: document.getElementById('app')! });
void app.init();
install.init();

if ('serviceWorker' in navigator && import.meta.env.PROD) {
  const hadController = !!navigator.serviceWorker.controller;
  navigator.serviceWorker.register('/sw.js').catch(() => {
    /* offline support is a bonus; the app still works online */
  });
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    // The very first install also "changes" the controller; only announce real updates.
    if (!hadController) return;
    // The page in memory is still the old version. Edits are saved on the
    // device before anything else, so reloading never loses work: do it as
    // soon as the person looks away (the app is hidden or switched), and
    // offer it right now in case they keep looking.
    if (document.hidden) {
      location.reload();
      return;
    }
    const onHide = () => {
      if (document.hidden) location.reload();
    };
    document.addEventListener('visibilitychange', onHide);
    app.say('ToDone was updated.', () => location.reload(), 'Reload');
  });
}
