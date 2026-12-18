// @vitest-environment jsdom
// A task's History popup: what it shows, and what it says when it cannot show it.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot, type FakeServer } from './harness';

vi.setConfig({ testTimeout: 30_000 });

let ui: Awaited<ReturnType<typeof boot>>;
let online = true;
afterEach(() => {
  ui?.close();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  online = true;
});

const OFFLINE = "You're offline. History will show when you're connected.";
const entry = (id: number, field: string, old: unknown, now: unknown) => ({ id, userId: 'kim', name: 'Kim', field, old, new: now, at: new Date().toISOString() });

/** A task with its details open, and a server that answers for its history as told. */
async function details(history: (before: string) => { status?: number; json?: unknown } | 'down') {
  ui = await boot();
  vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online);
  await ui.add('New list name', 'Home');
  await ui.add('New task', 'Dentist');
  const id = ui.app.engine!.tasks(ui.app.engine!.listIds()[0], null)[0].id;
  const fetched = globalThis.fetch;
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    const u = new URL(String(url), 'http://app.test');
    if (u.pathname === `/api/tasks/${id}/history`) {
      asked.push(u.searchParams.get('before') ?? '');
      const r = history(u.searchParams.get('before') ?? '');
      if (r === 'down') throw new TypeError('down');
      return new Response(JSON.stringify(r.json ?? {}), { status: r.status ?? 200 });
    }
    return fetched(url, init);
  }));
  const asked: string[] = [];
  await ui.settle();
  await ui.openDetails(ui.$('li.task'));
  return { id, asked, open: async () => ui.click(ui.$('.history-btn')) };
}
const page = (entries: unknown[], next = '') => ({ json: { entries, people: {}, ...(next ? { next } : {}) } });
const popup = () => ui.$('.sheet.popup .history')!.textContent!.replace(/\s+/g, ' ').trim();
const reconnect = async () => {
  online = true;
  window.dispatchEvent(new Event('online'));
  await ui.settle();
};

describe('a task\'s history', () => {
  it('shows who changed what, by day, with long text folded', async () => {
    const t = await details(() => page([entry(2, 'due_date', null, '2031-05-04'), entry(1, 'description', '', 'bring the forms')]));
    await t.open();
    expect(popup()).toContain('Today');
    expect(popup()).toContain('Kim set the due date to');
    expect(ui.$('.history details summary')!.textContent).toBe('Show the text');
    expect(ui.$('.history-text')!.textContent).toContain('bring the forms');
    expect(ui.$('.history-more')).toBeNull();
  });

  it('names lists from this device in moves, and subtasks by their title', async () => {
    let entries: unknown[] = [];
    const t = await details(() => page(entries));
    const here = ui.app.engine!.listIds()[0];
    const move = (id: number, field: string, sub: string | undefined, from: unknown, to: unknown) => ({ ...entry(id, field, undefined, undefined), sub, from, to });
    entries = [
      move(5, 'moved', undefined, { list: 'gone' }, { list: here }),
      move(4, 'moved_out', 'Forms', { list: here, under: 'Dentist' }, { list: here }),
      move(3, 'moved_out', 'Card', { list: here, under: 'Dentist' }, { list: 'gone' }),
      move(2, 'moved', 'Floss', { list: here }, { list: here, under: 'Dentist' }),
      { ...entry(1, 'completed', false, true), sub: 'Floss' },
    ];
    await t.open();
    expect(ui.$$('.history-entry').map((l) => l.textContent!.replace(/\s+/g, ' ').trim().replace(/ · .*/, ''))).toEqual([
      'Kim moved it from another list to Home',
      'Kim moved the subtask “Forms” to the top of the list',
      'Kim moved the subtask “Card” to another list',
      'Kim moved the subtask “Floss” here',
      'Kim completed the subtask “Floss”',
    ]);
  });

  it('marks a reminder entry as the reader\'s alone', async () => {
    const t = await details(() => page([entry(2, 'reminder', { at: new Date().toISOString(), onDue: '', repeat: '', days: [] }, null), entry(1, 'completed', false, true)]));
    await t.open();
    const lines = ui.$$('.history-entry').map((l) => l.textContent!);
    expect(lines[0]).toContain('removed a reminder for');
    expect(lines[0]).toContain('only you see this');
    expect(lines[1]).not.toContain('only you see this');
  });

  it('says so when there is nothing yet, also for a task the server has not had', async () => {
    let status = 200;
    const t = await details(() => (status === 200 ? page([]) : { status, json: { error: 'not found' } }));
    await t.open();
    expect(popup()).toContain('Changes made from now on will show here.');
    await ui.click(ui.$('.sheet.popup .sheet-close'));
    status = 404;
    await t.open();
    expect(popup()).toContain('Changes made from now on will show here.');
  });

  it('asks for older changes a page at a time', async () => {
    const t = await details((before) => (before === '' ? page([entry(2, 'completed', false, true)], '5.2') : page([entry(1, 'created', null, 'Dentist')])));
    await t.open();
    await ui.click(ui.$('.history-more'));
    expect(t.asked).toEqual(['', '5.2']);
    expect(popup()).toContain('Kim completed it');
    expect(popup()).toContain('Kim created it as “Dentist”');
    expect(ui.$('.history-more')).toBeNull();
  });

  it('closes on its own, leaving the task open', async () => {
    const t = await details(() => page([]));
    await t.open();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('.history')).toBeNull();
    expect(ui.$('.history-btn')).not.toBeNull();
    await t.open();
    await ui.go('#/settings');
    expect(ui.$('.history')).toBeNull();
  });
});

describe('history without a connection', () => {
  it('says it is offline at once and asks nothing, then loads by itself when connected', async () => {
    const t = await details(() => page([entry(1, 'completed', false, true)]));
    online = false;
    await t.open();
    expect(popup()).toContain(OFFLINE);
    expect(popup()).not.toContain('Changes made from now on');
    expect(popup()).not.toContain('Loading');
    expect(t.asked).toEqual([]);
    await reconnect();
    expect(popup()).toContain('Kim completed it');
    expect(popup()).not.toContain('offline');
  });

  it.each([
    ['cannot be reached', 'down' as const],
    ['is unwell', { status: 503 }],
    ['refuses', { status: 500 }],
  ])('offers to try again when the server %s', async (_name, bad) => {
    let answer: { status?: number; json?: unknown } | 'down' = bad;
    const t = await details(() => answer);
    await t.open();
    expect(popup()).toContain("Couldn't load history.");
    expect(popup()).not.toContain('Changes made from now on');
    answer = page([entry(1, 'completed', false, true)]);
    await ui.clickText('.history button', 'Try again');
    expect(popup()).toContain('Kim completed it');
    expect(popup()).not.toContain("Couldn't load");
  });

  it('says it is offline when the connection goes while it is loading', async () => {
    const t = await details(() => {
      online = false;
      return 'down';
    });
    await t.open();
    expect(popup()).toContain(OFFLINE);
  });

  it('keeps what is showing when the older changes cannot be had, and gets them on reconnecting', async () => {
    const t = await details((before) => (before === '' ? page([entry(2, 'completed', false, true)], '5.2') : page([entry(1, 'created', null, 'Dentist')])));
    await t.open();
    online = false;
    await ui.click(ui.$('.history-more'));
    expect(popup()).toContain('Kim completed it');
    expect(popup()).toContain("You're offline. Older changes will show when you're connected.");
    await reconnect();
    expect(t.asked).toEqual(['', '5.2']);
    expect(popup()).toContain('Kim created it as “Dentist”');
    expect(popup()).toContain('Kim completed it');
  });

  it('keeps "Last changed by", which comes from the device', async () => {
    await details(() => page([]));
    online = false;
    expect(ui.text()).toContain('Last changed by');
  });
});
