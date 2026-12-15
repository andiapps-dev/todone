// @vitest-environment jsdom
// The Inbox is shown with Today, Upcoming and Important, not among the lists.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { inboxId } from '../../src/lib/inbox';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const listNames = () => ui.$$('a.list-card .list-name').map((n) => n.textContent!.trim());

describe('the Inbox card', () => {
  it('sits last, after Today, Upcoming and Important, with what is left, opens the Inbox, and is not repeated below', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const inbox = e.createList('Inbox');
    e.createList('Groceries');
    e.addTask(inbox, 'one');
    e.addTask(inbox, 'two');
    const done = e.addTask(inbox, 'three')!;
    e.setCompleted(done, true);
    await ui.go('#/');
    const cards = ui.$$('.views a.view-card');
    expect(cards.map((c) => c.querySelector('.view-name')!.textContent)).toEqual(['Today', 'Upcoming', 'Important', 'Inbox']);
    expect(ui.$('.views')!.classList.contains('four')).toBe(true);
    expect(cards[3].getAttribute('href')).toBe(`#/l/${inbox}`);
    expect(cards[3].querySelector('.view-count')!.textContent).toBe('2');
    expect(listNames()).toEqual(['Groceries']);
    await ui.click(cards[3]);
    expect(ui.app.route).toMatchObject({ name: 'list', id: inbox });
  });

  it('is not there when the person has no Inbox, and the three cards look as they always did', async () => {
    ui = await boot();
    ui.app.engine!.createList('Groceries');
    await ui.go('#/');
    expect(ui.$$('.views a.view-card')).toHaveLength(3);
    expect(ui.$('.views')!.classList.contains('four')).toBe(false);
    expect(listNames()).toEqual(['Groceries']);
  });

  it('an Inbox that is the only list still shows (as the card), with no empty list section', async () => {
    ui = await boot();
    ui.app.engine!.createList('inbox ');
    await ui.go('#/');
    expect(ui.$$('.views a.view-card')).toHaveLength(4);
    expect(listNames()).toEqual([]);
  });

  it('is in the sidebar with the views too, and not among its lists', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const inbox = e.createList('Inbox');
    e.createList('Groceries');
    e.addTask(inbox, 'one');
    await ui.go(`#/l/${inbox}`);
    const views = ui.$$('.sidebar .side-list:first-of-type a .side-name').map((n) => n.textContent);
    expect(views).toEqual(['Today', 'Upcoming', 'Important', 'Inbox']);
    expect(ui.$('.sidebar a[aria-current="page"]')!.textContent).toContain('Inbox');
    expect(ui.$$('.sidebar .side-lists .side-name').map((n) => n.textContent)).toEqual(['Groceries']);
  });
});

describe('which list is the Inbox', () => {
  it('is one they own (any case), and none when there is none', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    expect(inboxId(e)).toBeNull();
    const a = e.createList('INBOX');
    expect(inboxId(e)).toBe(a);
    e.createList('Inbox 2');
    expect(inboxId(e)).toBe(a);
  });
});
