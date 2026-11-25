// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
const closeWindow = vi.fn();
beforeEach(() => {
  closeWindow.mockClear();
  window.close = closeWindow as unknown as typeof window.close;
});
afterEach(() => {
  ui?.close();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  history.replaceState(null, '', '/');
});

interface Seed {
  id: string;
  ids: Record<string, string>;
  user: NonNullable<Awaited<ReturnType<typeof boot>>['app']['user']>;
  saved: Record<string, string>;
}

/** A device that already has these lists (made in an earlier visit), ready for a share to arrive. */
async function device(names: string[], opts: { archived?: string[] } = {}): Promise<Seed> {
  ui = await boot();
  const ids: Record<string, string> = {};
  for (const n of names) ids[n] = ui.app.engine!.createList(n);
  for (const n of opts.archived ?? []) ui.app.engine!.setPrefs(ids[n], { archived: true });
  await ui.settle(10);
  const seed = { id: ids[names[0]], ids, user: ui.app.user!, saved: Object.fromEntries(Object.entries(localStorage)) };
  ui.close();
  return seed;
}

/** The share arrives. `pref` is what the server says about where shared things go (null: it cannot be reached). */
async function share(seed: Seed, query: Record<string, string>, pref: { listId: string; ask: boolean } | null, cached?: { listId: string; ask: boolean }) {
  ui = await boot({
    user: seed.user,
    before: () => {
      Object.entries(seed.saved).forEach(([k, v]) => localStorage.setItem(k, v));
      if (cached) localStorage.setItem(`todone.sharepref.${seed.user.id}`, JSON.stringify(cached));
      history.replaceState(null, '', '/share?' + new URLSearchParams(query).toString());
    },
    setup: (s) =>
      s.on('/api/settings/share', (_b, method) => {
        if (pref === null) return { status: 503, json: {} };
        return method === 'GET' ? { json: pref } : { json: pref };
      }),
  });
  await ui.settle(8);
  return ui;
}
const link = { url: 'https://example.com/a?id=7&utm_source=share', title: 'A great page' };
const tasksIn = (id: string) => ui.app.engine!.tasks(id, null).map((t) => t.title);

describe('sharing with a default list', () => {
  it('saves straight to it, says so, and then closes the window to return to the app you were in', async () => {
    const seed = await device(['Reading', 'Home']);
    await share(seed, link, { listId: seed.id, ask: false });
    expect(ui.$('.share-pick')).toBeNull(); // no picker was shown
    expect(ui.$('.share-done h1')!.textContent).toBe('Saved to “Reading”');
    expect(ui.$('.share-done-title')!.textContent).toBe('A great page');
    expect(tasksIn(seed.id)).toEqual(['A great page']);
    const saved = ui.app.engine!.tasks(seed.id, null)[0];
    expect(saved.url).toBe('https://example.com/a?id=7'); // share tracking is not kept

    expect(closeWindow).not.toHaveBeenCalled(); // not before it has been seen
    await new Promise((r) => setTimeout(r, 1000));
    expect(closeWindow).toHaveBeenCalledTimes(1);
  });

  it('says what to do when the browser would not close the window', async () => {
    const seed = await device(['Reading']);
    await share(seed, link, { listId: seed.id, ask: false });
    expect(ui.$('.share-done p.small')).toBeNull();
    await new Promise((r) => setTimeout(r, 1600));
    await ui.settle();
    expect(ui.$('.share-done p.small')!.textContent).toContain('switch back to the app you were in');
  });

  it('offers to open what was saved, finish, or change the setting', async () => {
    const seed = await device(['Reading']);
    await share(seed, link, { listId: seed.id, ask: false });
    const task = ui.app.engine!.tasks(seed.id, null)[0];
    await ui.clickText('.share-done .btn', 'Open it');
    expect(location.hash).toBe(`#/l/${seed.id}/t/${task.id}`);
    ui.close();

    await share(seed, { url: 'https://example.org/b', title: 'Another' }, { listId: seed.id, ask: false });
    await ui.clickText('.share-done .btn', 'Done');
    expect(ui.app.route.name).toBe('lists');
    ui.close();

    await share(seed, { url: 'https://example.org/c', title: 'Third' }, { listId: seed.id, ask: false });
    await ui.click(ui.find('.share-done .link-btn', 'Change where shared things go'));
    expect(ui.app.route).toEqual({ name: 'settings', section: 'sharing' });
  });

  it('shares the same page twice without adding it twice', async () => {
    const seed = await device(['Reading']);
    await share(seed, link, { listId: seed.id, ask: false });
    ui.close();
    await share(seed, { ...link, url: 'https://example.com/a?id=7&utm_source=other&utm_medium=x' }, { listId: seed.id, ask: false });
    expect(ui.$('.share-done h1')!.textContent).toBe('Already in “Reading”');
    expect(tasksIn(seed.id)).toEqual(['A great page']);
  });

  it('uses the address when the share had no title', async () => {
    const seed = await device(['Reading']);
    await share(seed, { url: 'https://example.com/' }, { listId: seed.id, ask: false });
    expect(tasksIn(seed.id)).toEqual(['example.com']);
  });

  it('works with no connection, from what this device last knew', async () => {
    const seed = await device(['Reading']);
    await share(seed, link, null, { listId: seed.id, ask: false });
    expect(ui.$('.share-done h1')!.textContent).toBe('Saved to “Reading”');
    expect(tasksIn(seed.id)).toEqual(['A great page']);
  });

  it('puts the words in the notes when they came with the link', async () => {
    const seed = await device(['Reading']);
    await share(seed, { title: 'Page', text: 'Worth it for the third section https://example.com/x' }, { listId: seed.id, ask: false });
    expect(ui.app.engine!.tasks(seed.id, null)[0].description).toBe('Worth it for the third section');
  });
});

describe('sharing when it should ask', () => {
  it('asks when no default is chosen, and offers to remember the choice', async () => {
    const seed = await device(['Reading', 'Home']);
    await share(seed, link, { listId: '', ask: false });
    expect(ui.$$('.share-pick').map((b) => b.textContent!.replace(/\s+/g, ' ').trim()).sort()).toEqual(['Home', 'Reading']);
    expect(ui.$('.share-always')).not.toBeNull();
    expect(closeWindow).not.toHaveBeenCalled();
  });

  it('asks when told to ask each time, with the default listed first and marked', async () => {
    const seed = await device(['Reading', 'Home', 'Zoo']);
    await share(seed, link, { listId: seed.ids['Zoo'], ask: true });
    expect(ui.$$('.share-pick .list-name').map((b) => b.textContent)).toEqual(['Zoo', 'Home', 'Reading']);
    expect(ui.$('.share-pick.default')!.textContent).toContain('default');
    expect(ui.$('.share-always')).toBeNull(); // they chose to be asked: no nagging to stop
  });

  it('saves to the list that is picked, and goes to it', async () => {
    const seed = await device(['Reading', 'Home']);
    await share(seed, link, { listId: '', ask: false });
    await ui.click(ui.find('.share-pick', 'Home'));
    expect(tasksIn(seed.ids['Home'])).toEqual(['A great page']);
    expect(location.hash).toBe(`#/l/${seed.ids['Home']}`);
    expect(ui.$('.toast')!.textContent).toContain('Saved to Home.');
    expect(ui.server.calls.some((c) => c.method === 'PUT' && c.path === '/api/settings/share')).toBe(false); // nothing remembered
  });

  it('"Always save to the list I pick" saves it and remembers it for the extension too', async () => {
    const seed = await device(['Reading', 'Home']);
    await share(seed, link, { listId: '', ask: false });
    await ui.click(ui.$('.share-always input'));
    await ui.click(ui.find('.share-pick', 'Home'));
    await ui.settle(6);
    const put = ui.server.calls.find((c) => c.method === 'PUT' && c.path === '/api/settings/share');
    expect(put!.body).toEqual({ listId: seed.ids['Home'], ask: false });
    expect(localStorage.getItem(`todone.sharepref.${seed.user.id}`)).toContain(seed.ids['Home']);
    expect(tasksIn(seed.ids['Home'])).toEqual(['A great page']);
  });

  it('still saves it, and says so, when the choice itself could not be remembered', async () => {
    const seed = await device(['Reading']);
    await share(seed, link, { listId: '', ask: false });
    ui.server.on('/api/settings/share', () => ({ status: 503, json: {} }));
    await ui.click(ui.$('.share-always input'));
    await ui.click(ui.find('.share-pick', 'Reading'));
    await ui.settle(6);
    expect(tasksIn(seed.id)).toEqual(['A great page']);
    expect(ui.$('.toast')!.textContent).toContain("couldn't remember");
  });

  it('asks, and says why, when the default list cannot be added to any more', async () => {
    const seed = await device(['Reading', 'Home'], { archived: ['Reading'] });
    await share(seed, link, { listId: seed.id, ask: false });
    expect(ui.$('.share-done')).toBeNull();
    expect(ui.$('.share-note')!.textContent).toContain("isn't available any more");
    expect(ui.$$('.share-pick').map((b) => b.textContent!.trim())).toEqual(['Home']); // an archived list is not offered
  });

  it('asks when there is nothing to save, so the person can type something', async () => {
    const seed = await device(['Reading']);
    await share(seed, {}, { listId: seed.id, ask: false });
    expect(ui.$('.share-done')).toBeNull();
    expect(ui.$('#share-title')).not.toBeNull();
  });

  it('asks when the server cannot be reached and nothing is remembered', async () => {
    const seed = await device(['Reading']);
    await share(seed, link, null);
    expect(ui.$('.share-pick')).not.toBeNull();
    expect(closeWindow).not.toHaveBeenCalled();
  });

  it('asks again with the problem shown when the default cannot take it', async () => {
    const seed = await device(['Reading']);
    await share(seed, { url: '', title: '   ' , text: ''}, { listId: seed.id, ask: false });
    await ui.click(ui.find('.share-pick', 'Reading'));
    expect(ui.$('[role="alert"]')!.textContent).toBe('Give it a title.');
  });
});

describe('choosing where shared things go', () => {
  async function settings(pref: { listId: string; ask: boolean }, names = ['Reading', 'Home']) {
    let current = pref; // the server remembers what it is sent
    ui = await boot({ setup: (s) => s.on('/api/settings/share', (body, method) => ((current = method === 'PUT' ? (body as typeof pref) : current), { json: current })) });
    const ids: Record<string, string> = {};
    for (const n of names) ids[n] = ui.app.engine!.createList(n);
    await ui.go('#/settings');
    await ui.settle(6);
    return ids;
  }
  const radio = (label: string) => ui.$<HTMLInputElement>(`input[type="radio"][aria-label="${label}"]`)!;
  const puts = () => ui.server.calls.filter((c) => c.method === 'PUT' && c.path === '/api/settings/share').map((c) => c.body);

  it('shows what is chosen now', async () => {
    const ids = await settings({ listId: '', ask: false });
    expect(radio('Ask me which list each time').checked).toBe(true);
    expect(ui.$('select[aria-label="List for shared things"]')).toBeNull();
    ui.close();
    await settings({ listId: 'unused', ask: false });
    expect(radio('Ask me which list each time').checked).toBe(true); // a list that is not there reads as none
    expect(ids).toBeTruthy();
  });

  it('turns on saving straight to a list, starting with the first one, and remembers it on this device', async () => {
    const ids = await settings({ listId: '', ask: false });
    await ui.click(radio('Save straight to a list'));
    expect(puts()).toEqual([{ listId: ids['Home'], ask: false }]); // by name: Home comes before Reading
    expect(ui.$('select[aria-label="List for shared things"]')).not.toBeNull();
    expect(radio('Save straight to a list').checked).toBe(true);
    expect(ui.text()).toContain('Saved');
    expect(localStorage.getItem(`todone.sharepref.${ui.app.user!.id}`)).toContain(ids['Home']);
  });

  it('changes which list, and switching back to asking keeps the list for next time', async () => {
    const ids = await settings({ listId: 'x', ask: false });
    await ui.click(radio('Save straight to a list'));
    const select = ui.$<HTMLSelectElement>('select[aria-label="List for shared things"]')!;
    select.value = ids['Reading'];
    select.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle(6);
    expect(puts().at(-1)).toEqual({ listId: ids['Reading'], ask: false });
    await ui.click(radio('Ask me which list each time'));
    expect(puts().at(-1)).toEqual({ listId: ids['Reading'], ask: true });
  });

  it('starts on the saved list when one is chosen', async () => {
    ui = await boot({ setup: (s) => s.on('/api/settings/share', () => ({ json: { listId: '', ask: false } })) });
    const id = ui.app.engine!.createList('Reading');
    ui.server.on('/api/settings/share', () => ({ json: { listId: id, ask: false } }));
    await ui.go('#/settings');
    await ui.settle(6);
    expect(radio('Save straight to a list').checked).toBe(true);
    expect(ui.$<HTMLSelectElement>('select[aria-label="List for shared things"]')!.value).toBe(id);
  });

  it('shows the reason when the server refuses', async () => {
    await settings({ listId: '', ask: false });
    ui.server.on('/api/settings/share', (_b, method) => (method === 'PUT' ? { status: 400, json: { error: 'bad request: choose a list you can add to' } } : { json: { listId: '', ask: false } }));
    await ui.click(radio('Save straight to a list'));
    expect(ui.text()).toContain('choose a list you can add to');
    expect(radio('Ask me which list each time').checked).toBe(true); // nothing changed
  });

  it('cannot choose a list when there are none, and says what to do', async () => {
    await settings({ listId: '', ask: false }, []);
    expect(radio('Save straight to a list').disabled).toBe(true);
    expect(ui.text()).toContain('Make a list first');
  });

  it('does not offer archived or read-only lists', async () => {
    const ids = await settings({ listId: '', ask: false }, ['Reading', 'Old']);
    ui.app.engine!.setPrefs(ids['Old'], { archived: true });
    await ui.settle();
    await ui.click(radio('Save straight to a list'));
    const options = ui.$$('select[aria-label="List for shared things"] option').map((o) => o.textContent);
    expect(options).toEqual(['Reading']);
  });

  it('says it needs a connection, and shows what this device last knew', async () => {
    ui = await boot({ setup: (s) => s.on('/api/settings/share', () => ({ status: 503, json: {} })) });
    ui.app.engine!.createList('Reading');
    await ui.go('#/settings');
    await ui.settle(6);
    expect(ui.text()).toContain('need a connection');
    expect(radio('Ask me which list each time').disabled).toBe(true);
  });
});
