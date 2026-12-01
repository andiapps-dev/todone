// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const css = () => readFileSync('src/app.css', 'utf8');
const rule = (selector: string): string => {
  const m = new RegExp(`(?:^|\\n)${selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*\\{([^}]*)\\}`).exec(css());
  expect(m, `no rule for ${selector}`).not.toBeNull();
  return m![1];
};

async function listWith(...titles: string[]) {
  ui = await boot();
  await ui.add('New list name', 'Chores');
  for (const t of [...titles].reverse()) await ui.add('New task', t);
  return ui;
}

describe('the microphone lives in the add bar', () => {
  it('is beside the send button on a list and on the lists page, and not in the top bar', async () => {
    await listWith('A');
    expect(ui.$('.composer button[aria-label="Add by voice"]')).not.toBeNull();
    expect(ui.$('.topbar button[aria-label="Add by voice"]')).toBeNull();
    await ui.go('#/');
    expect(ui.$('.composer button[aria-label="Add by voice"]')).not.toBeNull();
    expect(ui.$('.topbar button[aria-label="Add by voice"]')).toBeNull();
  });

  it('opens its panel outside the add bar, which is positioned with a transform that would otherwise capture it', async () => {
    await listWith('A');
    await ui.click(ui.$('.composer button[aria-label="Add by voice"]'));
    const panel = ui.$('.sheet .say');
    expect(panel).not.toBeNull();
    expect(panel!.closest('.composer')).toBeNull();
  });

  it('leaves the top bar to the title: only home, search, the bell, the sync dot and the menu are left', async () => {
    await listWith('A');
    const bar = ui.$('.topbar .bar-actions')!;
    expect(bar.querySelector('[aria-label="Search"], [aria-label^="Search"]')).not.toBeNull();
    expect(bar.querySelector('[aria-label="List options"]')).not.toBeNull();
    expect(bar.querySelectorAll('button, a').length).toBeLessThanOrEqual(5); // the sync dot can be tapped
  });
});

describe('a menu never runs behind the add bar', () => {
  /** Pretend the page has a button at the top and an add bar lower down (jsdom does no layout of its own). */
  function fakeLayout(rects: Record<string, Partial<DOMRect>>) {
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
      for (const [cls, r] of Object.entries(rects)) if (this.classList.contains(cls)) return { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0, x: 0, y: 0, toJSON() {}, ...r } as DOMRect;
      return { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0, x: 0, y: 0, toJSON() {} } as DOMRect;
    });
    vi.stubGlobal('innerHeight', 900);
  }

  it('ends above the add bar, not at the bottom of the screen', async () => {
    await listWith('A');
    fakeLayout({ 'menu-root': { top: 40, bottom: 90 }, composer: { top: 800, bottom: 900 } });
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect((ui.$('.menu') as HTMLElement).style.maxHeight).toBe(`${800 - 90 - 16}px`);
  });

  it('uses the whole screen when there is no bar below it', async () => {
    ui = await boot();
    fakeLayout({ 'menu-root': { top: 40, bottom: 90 } });
    await ui.click(ui.$('button[aria-label="Account"]'));
    expect((ui.$('.menu') as HTMLElement).style.maxHeight).toBe(`${900 - 90 - 16}px`);
  });
});

describe('the bar for picking several tasks', () => {
  async function picking() {
    await listWith('A', 'B', 'C');
    ui.app.engine!.createList('Elsewhere');
    await ui.settle();
    ui.app.startSelect(ui.app.engine!.tasks(ui.app.engine!.listIds().find((id) => ui.app.engine!.listName(id) === 'Chores')!, null)[0].id);
    await ui.settle();
  }
  const labels = () => ui.$$('.select-bar .sb-btn').map((b) => b.textContent!.trim());

  it('gives every action a word as well as an icon, in two rows with the count on top', async () => {
    await picking();
    expect(labels()).toEqual(['Done', 'Date', 'Important', 'On top', 'Move', 'Delete']);
    expect(ui.$$('.select-bar .sb-btn svg.icon')).toHaveLength(6); // drawn icons, one style
    expect(ui.$('.select-bar .sb-top .count')!.textContent).toBe('1 selected');
    expect(ui.$('.select-bar .sb-top button[aria-label="Cancel selecting"]')).not.toBeNull();
  });

  it('offers Not important when everything picked is important, and still offers Move (within the one list there is)', async () => {
    await listWith('A');
    const id = ui.app.engine!.listIds()[0];
    const t = ui.app.engine!.tasks(id, null)[0].id;
    ui.app.engine!.setImportant(t, true);
    ui.app.startSelect(t);
    await ui.settle();
    expect(labels()).toEqual(['Done', 'Date', 'Not important', 'On top', 'Move', 'Delete']);
  });

  it('shows no stars on the rows while picking, but keeps their place so nothing shifts', async () => {
    await picking();
    expect(ui.$('ul.tasks .star-btn')).toBeNull();
    expect(ui.$$('ul.tasks .star-gap')).toHaveLength(3);
    ui.app.endSelect();
    await ui.settle();
    expect(ui.$$('ul.tasks .star-btn')).toHaveLength(3);
  });

  it('opens its menus upwards (the bar is at the bottom of the screen), each lined up with its own button', async () => {
    await picking();
    await ui.click(ui.$('.select-bar button[aria-label="Date: schedule the selected tasks"]'));
    const date = ui.$('.select-bar .menu')!;
    expect(date.classList.contains('up')).toBe(true);
    expect(date.classList.contains('left')).toBe(true); // a button on the left edge must not send its menu off the left of the screen
    await ui.click(ui.$('.select-bar button[aria-label="Date: schedule the selected tasks"]')); // close it
    // Move is not a menu: it opens the same screen as moving one task does (see movepicker.test.ts).
    await ui.click(ui.$('.select-bar button[aria-label="Move the selected tasks"]'));
    expect(ui.$('.select-bar .menu')).toBeNull();
    expect(ui.$('.sheet .place-list, .sheet [aria-label="Move to"]')).not.toBeNull();
  });

  it('has the rules that make it so: opens upwards, and the labels are a small size under the icon', () => {
    expect(rule('.menu.up')).toMatch(/bottom:\s*calc\(100% \+ 6px\)/);
    expect(rule('.menu.left')).toMatch(/left:\s*0/);
    expect(rule('.sb-btn')).toMatch(/flex-direction:\s*column/);
  });
});

describe('the quick actions list', () => {
  it('gives every action the same drawn icon in the same column, including Open details', async () => {
    await listWith('A');
    ui.app.openActions(ui.app.engine!.tasks(ui.app.engine!.listIds()[0], null)[0].id);
    await ui.settle();
    const buttons = ui.$$('.action-list button');
    expect(buttons.length).toBeGreaterThanOrEqual(6); // (Move… appears when there is somewhere to go)
    for (const b of buttons) {
      expect(b.querySelector('svg.icon'), b.textContent!).not.toBeNull();
      expect(b.querySelector('span')!.textContent!.trim().length).toBeGreaterThan(0);
    }
    expect(buttons.map((b) => b.textContent!.trim())).toContain('Open details');
    expect(rule('.action-list button .icon')).toMatch(/width:\s*22px/); // one icon width, so the words line up
  });
});

describe('the Settings screen', () => {
  it('lays each preference out the same way: what it does, then a quieter line about it', async () => {
    ui = await boot({ hash: '#/settings' });
    const rows = ui.$$('.settings .switch-row');
    expect(rows.length).toBeGreaterThanOrEqual(4);
    for (const r of rows) {
      const t = r.querySelector('.sw-text')!;
      expect(t, r.textContent!).not.toBeNull();
      expect(t.children).toHaveLength(2);
      expect(t.children[1].classList.contains('dim')).toBe(true);
    }
  });

  it('styles its time and choice boxes like the rest of the app, not as the browser draws them', async () => {
    ui = await boot({ hash: '#/settings' });
    const box = ui.$<HTMLInputElement>('section[aria-label="Your day"] input[aria-label="Morning summary time"]')!;
    expect(box.classList.contains('pref-input')).toBe(true);
    expect(ui.$('select[aria-label="Snooze length"]')!.classList.contains('pref-input')).toBe(true);
    expect(rule('.pref-input')).toMatch(/border-radius:\s*12px/);
  });

  it('keeps every checkbox the same size so the labels start in one column', () => {
    const r = rule('.switch-row input');
    expect(r).toMatch(/flex:\s*none/);
    expect(r).toMatch(/width:\s*22px/);
  });
});

describe('a list\'s name on a phone', () => {
  it('has its own full-width line under the buttons, on list pages only', async () => {
    ui = await boot();
    await ui.add('New list name', 'A list with rather a long name for a phone');
    expect(ui.$('.topbar')!.classList.contains('stacked')).toBe(true);
    await ui.go('#/today');
    expect(ui.$('.topbar')!.classList.contains('stacked')).toBe(false);
    const css_ = css();
    const phone = css_.slice(css_.indexOf('@media (max-width: 959px) {\n  .topbar.stacked'));
    expect(phone).toMatch(/\.topbar\.stacked \{[^}]*flex-wrap:\s*wrap/);
    expect(phone).toMatch(/\.topbar\.stacked \.bar-title \{[^}]*flex-basis:\s*100%/);
  });
});

describe('the trail at the top of a task\'s details', () => {
  it('is one line that shrinks, and stays clear of the close button', () => {
    const r = rule('.crumbs');
    expect(r).toMatch(/flex-wrap:\s*nowrap/);
    expect(r).toMatch(/padding-right:\s*40px/);
    expect(rule('.crumb')).toMatch(/flex:\s*0 1 auto/); // it may shrink, down to an ellipsis
  });
});

describe('the last step of the trail', () => {
  it('sits on the same line as the others: the margins .parent-link has elsewhere are cancelled inside the trail', () => {
    const r = rule('.crumbs .parent-link');
    expect(r).toMatch(/margin:\s*0/);
    expect(r).toMatch(/display:\s*inline-flex/);
  });
});

describe('the Connect page', () => {
  it('does not number its headings, since the install steps under the first are numbered', async () => {
    ui = await boot({ hash: '#/connect' });
    const heads = ui.$$('.connect-h').map((h) => h.textContent!.trim());
    for (const h of heads) expect(h, h).not.toMatch(/^\d/);
    expect(heads).toContain('First, install the extension');
    expect(heads).toContain('Then make a connection code');
    expect(ui.$$('.connect-steps li')).toHaveLength(4);
  });
});
