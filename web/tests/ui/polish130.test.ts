// @vitest-environment jsdom
// 1.30 interface polish: what each fix does, and that very long names do not break the layout.
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  localStorage.clear();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const css = () => readFileSync('src/app.css', 'utf8');
const LONG = 'Renew the registration for the family minivan and also ask the garage about the strange rattling noise from the back left wheel '.repeat(3).trim();

function touchScreen() {
  window.matchMedia = ((q: string) => ({ matches: q === '(hover: none)', media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, onchange: null, dispatchEvent: () => false })) as unknown as typeof window.matchMedia;
}
async function listWithTask(title: string) {
  const e = ui.app.engine!;
  const list = e.createList('Chores');
  e.addTask(list, title, { index: -1 });
  await ui.go(`#/l/${list}`);
  return { e, list };
}

describe('the “press and hold” hint', () => {
  it('shows at most three times, then never again', async () => {
    for (const [before, shown] of [[0, true], [2, true], [3, false]] as const) {
      ui = await boot();
      touchScreen();
      localStorage.setItem('todone.tip.hold.shown', String(before));
      await listWithTask('One');
      expect(ui.$('.hold-tip') !== null, `after ${before} showings`).toBe(shown);
      expect(localStorage.getItem('todone.tip.hold.shown')).toBe(String(shown ? before + 1 : before));
      ui.close();
    }
  });
  it('is gone for good after “Got it”, and sits on one line with it', async () => {
    ui = await boot();
    touchScreen();
    await listWithTask('One');
    const tip = ui.$('.hold-tip')!;
    expect(tip.querySelector('button')!.textContent).toBe('Got it');
    expect(tip.children.length).toBe(2); // the sentence and the button share one row
    await ui.click(tip.querySelector('button'));
    expect(ui.$('.hold-tip')).toBeNull();
    expect(localStorage.getItem('todone.tip.hold')).toBe('1');
  });
  it('is not repeated inside a task opened as its own page', async () => {
    ui = await boot();
    touchScreen();
    const { e, list } = await listWithTask('Party');
    const party = e.addTask(list, 'Party2', { index: -1 })!;
    e.addTask(list, 'Cake', { parent: party, index: -1 });
    await ui.go(`#/l/${list}/z/${party}`);
    expect(ui.$('.zoom-head')).not.toBeNull();
    expect(ui.$('.hold-tip')).toBeNull();
  });
});

describe('the hint’s button', () => {
  it('is a full-size touch target', () => {
    expect(css()).toMatch(/\.hold-tip \.link-btn \{[^}]*min-height: 44px/);
  });
});

describe('date shortcuts', () => {
  it('highlight one chip only, even when two presets name the same day', () => {
    const src = readFileSync('src/components/DateChips.svelte', 'utf8');
    expect(src).toContain('class:on={chosen === c.id}');
    expect(src).toContain('aria-pressed={chosen === c.id}');
  });
});

describe('navigation icons', () => {
  it('the home cards and the sidebar keep their emoji', async () => {
    ui = await boot();
    ui.app.engine!.createList('Chores');
    await ui.go('#/');
    const icons = ui.$$('.view-card .view-icon').map((e) => e.textContent);
    expect(icons.slice(0, 3)).toEqual(['☀️', '📅', '⭐']);
    expect(readFileSync('src/components/Sidebar.svelte', 'utf8')).toMatch(/☀️[\s\S]*📅[\s\S]*⭐/u);
  });
  it('What’s new has its own icon, not the Important star', () => {
    expect(readFileSync('src/components/AccountMenu.svelte', 'utf8')).toMatch(/sparkle/);
  });
});

describe('Trash and Help wording', () => {
  it('an empty Trash says the 30 days once', async () => {
    ui = await boot();
    await ui.go('#/trash');
    expect((document.body.textContent ?? '').match(/30 days/g)).toHaveLength(1);
  });
  it('Help opens with a start-here paragraph', async () => {
    ui = await boot();
    await ui.go('#/help');
    expect(ui.$('.help > .help-intro')!.textContent).toMatch(/^Start here:/);
  });
  it('an empty Search suggests what to try', async () => {
    ui = await boot();
    await ui.go('#/search');
    expect(ui.$('.empty-state')!.textContent).toMatch(/Try a person/);
  });
});

describe('Reminders that are due now', () => {
  it('use the accent colour, not the red of an overdue date', () => {
    expect(css()).toMatch(/\.chip-s\.now \{ color: var\(--accent\)/);
    expect(readFileSync('src/components/Reminders.svelte', 'utf8')).toContain('class:now={isDue}');
  });
});

describe('long names', () => {
  it('a very long task title wraps inside its row and the row cannot be wider than the screen', async () => {
    ui = await boot();
    await listWithTask(LONG);
    const title = ui.$('li.task .title')!;
    expect(title.textContent).toBe(LONG); // never cut in the data, only wrapped on screen
    expect(css()).toMatch(/\.task-main \.title \{[^}]*overflow-wrap: anywhere/);
  });
  it('a long list name and a long task name reach the zoom header, which wraps them', async () => {
    ui = await boot();
    const { e, list } = await listWithTask(LONG);
    const t = e.addTask(list, LONG, { index: -1 })!;
    e.addTask(list, 'Child', { parent: t, index: -1 });
    await ui.go(`#/l/${list}/z/${t}`);
    expect(ui.$('.zoom-title')!.textContent).toBe(LONG);
    expect(ui.$('.zoom-title')!.classList.contains('long')).toBe(true); // smaller type so it does not fill the screen
    expect(css()).toMatch(/\.topbar\.stacked\.sub \.bar-title \{[^}]*-webkit-line-clamp: 1/);
    expect(css()).toMatch(/\.zoom-crumbs a \{[^}]*text-overflow: ellipsis/);
  });
  it('the key list stacks its buttons under the details on a phone and wraps long key names', () => {
    expect(css()).toMatch(/@media \(max-width: ?560px\)[\s\S]*\.token-buttons/);
    expect(css()).toMatch(/overflow-wrap: anywhere/);
  });
  it('the task sheet’s bottom row stays on screen while the sheet scrolls', () => {
    expect(css()).toMatch(/\.sheet-foot \{[^}]*position: sticky/);
  });
  it('the select bar’s buttons shrink and cut a long label instead of overflowing', () => {
    expect(css()).toMatch(/\.sb-btn \{[^}]*min-width: 0/);
    expect(css()).toMatch(/\.sb-btn span \{[^}]*text-overflow: ellipsis/);
  });
});
