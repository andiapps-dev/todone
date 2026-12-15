// @vitest-environment jsdom
// Reported: after clicking something in the sidebar, / opened Search without the cursor in the box.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const box = () => ui.$<HTMLInputElement>('.search-box input')!;
async function onAList() {
  ui = await boot();
  const id = ui.app.engine!.createList('Groceries');
  await ui.go(`#/l/${id}`);
  const link = ui.$<HTMLAnchorElement>(`.sidebar a[href="#/l/${id}"]`)!;
  link.focus(); // where a click in the sidebar leaves it
  expect(document.activeElement).toBe(link);
  return { id, link };
}
async function slash() {
  await ui.key(document.activeElement, '/');
  window.dispatchEvent(new HashChangeEvent('hashchange'));
  await ui.settle();
}

describe('the / key', () => {
  it('puts the cursor in the search box, wherever it was', async () => {
    const t = await onAList();
    await slash();
    expect(location.hash).toBe(`#/search/${t.id}`);
    expect(document.activeElement).toBe(box());
  });

  it('brings the cursor back to the box when already searching, keeping what is searched', async () => {
    const t = await onAList();
    await slash();
    t.link.isConnected ? t.link.focus() : ui.$<HTMLAnchorElement>('.sidebar a')!.focus();
    expect(document.activeElement).not.toBe(box());
    await slash();
    expect(location.hash).toBe(`#/search/${t.id}`); // still this list, not widened to all of them
    expect(document.activeElement).toBe(box());
  });

  it('the Search link in the sidebar leaves the cursor in the box too', async () => {
    await onAList();
    const link = ui.$<HTMLAnchorElement>('.sidebar a[href="#/search"]')!;
    link.focus();
    await ui.go('#/search');
    expect(document.activeElement).toBe(box());
  });
});
