import { describe, expect, it } from 'vitest';
import { listHash, parseRoute } from '../src/app.svelte';

const L = '11111111-1111-4111-8111-111111111111';
const Z = '33333333-3333-4333-8333-333333333333';
const T = '22222222-2222-4222-8222-222222222222';

describe('the address of a list, zoomed into a task or not', () => {
  it('reads a list, a zoom level, a task, and a task on top of a zoom level', () => {
    expect(parseRoute(`#/l/${L}`)).toEqual({ name: 'list', id: L, zoom: undefined, task: undefined });
    expect(parseRoute(`#/l/${L}/z/${Z}`)).toEqual({ name: 'list', id: L, zoom: Z, task: undefined });
    expect(parseRoute(`#/l/${L}/t/${T}`)).toEqual({ name: 'list', id: L, zoom: undefined, task: T });
    expect(parseRoute(`#/l/${L}/z/${Z}/t/${T}`)).toEqual({ name: 'list', id: L, zoom: Z, task: T });
  });

  it('refuses anything that is not exactly that shape', () => {
    for (const h of [`#/l/${L}/z/`, `#/l/${L}/z/nope`, `#/l/${L}/t/${T}/z/${Z}`, `#/l/${L}/z/${Z}/z/${Z}`, `#/l/${L}/x/${Z}`, `#/l/${L}/z/${Z}/t/`]) {
      expect(parseRoute(h).name, h).toBe('lists');
    }
  });

  it('builds the address it reads, with each part only when there is one', () => {
    expect(listHash(L)).toBe(`#/l/${L}`);
    expect(listHash(L, { zoom: Z })).toBe(`#/l/${L}/z/${Z}`);
    expect(listHash(L, { task: T })).toBe(`#/l/${L}/t/${T}`);
    expect(listHash(L, { zoom: Z, task: T })).toBe(`#/l/${L}/z/${Z}/t/${T}`);
    expect(listHash(L, { zoom: null, task: undefined })).toBe(`#/l/${L}`);
    for (const o of [{}, { zoom: Z }, { task: T }, { zoom: Z, task: T }]) {
      const r = parseRoute(listHash(L, o));
      expect(r).toMatchObject({ name: 'list', id: L, zoom: (o as { zoom?: string }).zoom, task: (o as { task?: string }).task });
    }
  });
});
