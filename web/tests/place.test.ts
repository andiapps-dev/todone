import { describe, expect, it } from 'vitest';
import { isLaunch, planRestore, worthRemembering } from '../src/lib/place';

const L = '11111111-1111-4111-8111-111111111111';
const T = '22222222-2222-4222-8222-222222222222';
const Z = '33333333-3333-4333-8333-333333333333';
const has = { list: (id: string) => id === L, task: (l: string, t: string) => l === L && (t === T || t === Z) };
const none = { list: () => false, task: () => false };

describe('restoring the last place', () => {
  it('goes back to a list, with the Lists screen underneath so Back works', () => {
    expect(planRestore(`#/l/${L}`, '', has)).toEqual([`#/l/${L}`]);
  });
  it('goes back to an open task on top of its list', () => {
    expect(planRestore(`#/l/${L}/t/${T}`, '#/', has)).toEqual([`#/l/${L}`, `#/l/${L}/t/${T}`]);
  });
  it('falls back to the list when the task is gone, and to nothing when the list is', () => {
    expect(planRestore(`#/l/${L}/t/${T}`, '', { ...has, task: () => false })).toEqual([`#/l/${L}`]);
    expect(planRestore(`#/l/${L}`, '', none)).toEqual([]);
  });
  it('goes back to a level you had zoomed into, with the list under it so Back goes up one step at a time', () => {
    expect(planRestore(`#/l/${L}/z/${Z}`, '', has)).toEqual([`#/l/${L}`, `#/l/${L}/z/${Z}`]);
    expect(planRestore(`#/l/${L}/z/${Z}/t/${T}`, '', has)).toEqual([`#/l/${L}`, `#/l/${L}/z/${Z}`, `#/l/${L}/z/${Z}/t/${T}`]);
  });
  it('falls back to the list when the level you were on is gone, keeping the task if it is still there', () => {
    const noZoom = { ...has, task: (l: string, t: string) => l === L && t === T };
    expect(planRestore(`#/l/${L}/z/${Z}`, '', noZoom)).toEqual([`#/l/${L}`]);
    expect(planRestore(`#/l/${L}/z/${Z}/t/${T}`, '', noZoom)).toEqual([`#/l/${L}`, `#/l/${L}/t/${T}`]);
  });
  it('restores the Today and Important views', () => {
    expect(planRestore('#/today', '', none)).toEqual(['#/today']);
    expect(planRestore('#/important', '', none)).toEqual(['#/important']);
  });
  it('never overrides a link or notification that opened a specific place', () => {
    expect(planRestore(`#/l/${L}`, '#/reminders', has)).toEqual([]);
    expect(planRestore('#/today', `#/l/${L}/t/${T}`, has)).toEqual([]);
  });
  it('ignores nothing-saved, the Lists screen and junk', () => {
    expect(planRestore(null, '', has)).toEqual([]);
    expect(planRestore('#/', '', has)).toEqual([]);
    expect(planRestore('#/l/not-a-uuid', '', has)).toEqual([]);
    expect(planRestore('javascript:alert(1)', '', has)).toEqual([]);
  });
  it('only remembers real places', () => {
    expect(worthRemembering(`#/l/${L}`)).toBe(true);
    expect(worthRemembering(`#/l/${L}/z/${Z}`)).toBe(true);
    expect(worthRemembering('#/today')).toBe(true);
    expect(worthRemembering('#/')).toBe(true);
    expect(worthRemembering('#/notifications')).toBe(false);
    expect(worthRemembering('#/settings')).toBe(false);
    expect(worthRemembering('#/help')).toBe(false);
    expect(worthRemembering('#/activity')).toBe(false);
    expect(worthRemembering('#/search')).toBe(false);
    expect(isLaunch('')).toBe(true);
  });
});
