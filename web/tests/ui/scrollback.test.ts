// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LevelScroll } from '../../src/lib/levelscroll';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('LevelScroll', () => {
  it('lands back where it was when returning from deeper, and at the top when going in', () => {
    const s = new LevelScroll();
    s.leave(null, 900);
    expect(s.arrive('a', false)).toBe(0); // going into a task
    expect(s.arrive(null, true)).toBe(900); // and back out of it
    expect(s.arrive(null, true)).toBe(900); // still remembered until the level is entered afresh
    expect(s.arrive(null, false)).toBe(0);
    expect(s.arrive(null, true)).toBe(0); // forgotten once it was entered from above
  });
});

describe('going into a task and back', () => {
  it('puts the page back where it was, and starts a task you go into at its top', async () => {
    ui = await boot();
    const e = ui.app.engine!;
    const list = e.createList('Home projects');
    const tasks = ['A', 'B', 'C'].map((t) => e.addTask(list, t, { index: -1 })!);
    const sub = e.addTask(list, 'Inner', { parent: tasks[1], index: -1 })!;
    let y = 0;
    Object.defineProperty(window, 'scrollY', { configurable: true, get: () => y });
    const scrollTo = vi.fn((o: ScrollToOptions) => void (y = o.top ?? 0));
    Object.defineProperty(document, 'scrollingElement', { configurable: true, value: { scrollTo } });

    await ui.go(`#/l/${list}`);
    y = 640; // scrolled down the list
    await ui.go(`#/l/${list}/z/${tasks[1]}`); // into B
    expect(scrollTo).toHaveBeenLastCalledWith({ top: 0 });
    y = 30;
    await ui.go(`#/l/${list}/z/${sub}`); // a level deeper
    await ui.go(`#/l/${list}`); // and back out (a swipe back)
    expect(scrollTo).toHaveBeenLastCalledWith({ top: 640 });
    // Into it afresh is the top again.
    await ui.go(`#/l/${list}/z/${tasks[1]}`);
    expect(scrollTo).toHaveBeenLastCalledWith({ top: 0 });
  });
});
