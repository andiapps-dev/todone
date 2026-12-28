// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
let restore: (() => void)[] = [];
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  for (const r of restore) r();
  restore = [];
});

function onNavigator(name: 'share' | 'clipboard', value: unknown) {
  Object.defineProperty(navigator, name, { configurable: true, value });
  restore.push(() => delete (navigator as unknown as Record<string, unknown>)[name]);
}
const touch = () => {
  window.matchMedia = ((q: string) => ({ matches: q === '(pointer: coarse)', media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
};

/** A list with a sublist in it (and a plain task), with the clipboard and the share sheet standing by. */
async function setup(opts: { share?: () => Promise<void>; write?: () => Promise<void> } = {}) {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Groceries ' + Math.random());
  const sub = e.addTask(list, 'BJs', { index: -1 })!;
  e.addTask(list, 'Paper towels', { parent: sub, index: -1 });
  const plain = e.addTask(list, 'Milk', { index: -1 })!;
  const copied: string[] = [];
  const shared: unknown[] = [];
  onNavigator('clipboard', { writeText: opts.write ?? (async (t: string) => void copied.push(t)) });
  onNavigator('share', async (data: unknown) => {
    shared.push(data);
    await opts.share?.();
  });
  return { list, sub, plain, copied, shared };
}
const menu = () => ui.click(ui.$('button[aria-label="List options"]'));
const items = () => ui.$$('[role="menuitem"]').filter((b) => b.textContent!.trim() === 'Share link');
const url = (hash: string) => `${location.origin}/${hash}`;

describe('sharing a link to a list or a sublist', () => {
  it('copies the list\'s address from the list menu, and says who can open it', async () => {
    const { list, copied, shared } = await setup();
    await ui.go(`#/l/${list}`);
    await menu();
    await ui.clickText('[role="menuitem"]', 'Share link');
    expect(copied).toEqual([url(`#/l/${list}`)]);
    expect(shared).toEqual([]); // a mouse: no share sheet
    expect(ui.text()).toContain('Only people on this list can open it');
  });

  it('inside a sublist, the first Share link is for the sublist', async () => {
    const { list, sub, copied } = await setup();
    await ui.go(`#/l/${list}/z/${sub}`);
    await menu();
    await ui.click(items()[0]);
    expect(copied).toEqual([url(`#/l/${list}/z/${sub}`)]);
  });

  it('opens the share sheet on a touch screen, and says nothing when it is closed', async () => {
    const { list, sub, copied, shared } = await setup({ share: () => Promise.reject(Object.assign(new Error('closed'), { name: 'AbortError' })) });
    touch();
    await ui.app.shareLink(list, sub, 'BJs');
    expect(shared).toEqual([{ title: 'BJs', url: url(`#/l/${list}/z/${sub}`) }]);
    expect(copied).toEqual([]);
    await ui.settle();
    expect(ui.text()).not.toContain('Link copied');
  });

  it('copies instead when the share sheet fails, and says so when it cannot copy either', async () => {
    const { list, copied } = await setup({ share: () => Promise.reject(new Error('no')) });
    touch();
    await ui.app.shareLink(list, null, 'Groceries');
    expect(copied).toEqual([url(`#/l/${list}`)]);
    onNavigator('clipboard', { writeText: () => Promise.reject(new Error('denied')) });
    await ui.app.shareLink(list, null, 'Groceries');
    await ui.settle();
    expect(ui.text()).toContain('Could not copy');
  });

  it('is offered on a sublist\'s quick actions, not on a plain task\'s', async () => {
    const { list, sub, plain, copied } = await setup();
    await ui.go(`#/l/${list}`);
    const action = () => ui.$$('.action-list button').find((b) => b.textContent!.trim() === 'Share link') ?? null;
    ui.app.openActions(plain);
    await ui.settle();
    expect(ui.$('.action-list')).not.toBeNull();
    expect(action()).toBeNull();
    await ui.click(ui.$('button[aria-label="Close"]'));
    ui.app.openActions(sub);
    await ui.settle();
    await ui.click(action());
    expect(copied).toEqual([url(`#/l/${list}/z/${sub}`)]);
  });

  it('brings a signed-out person back to the page they were sent', async () => {
    const hash = '#/l/11111111-1111-4111-8111-111111111111';
    ui = await boot({ user: null, hash });
    expect(ui.$('a.btn.primary')!.getAttribute('href')).toBe(`/auth/login?return=${encodeURIComponent('/' + hash)}`);
  });
});
