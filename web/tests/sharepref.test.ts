import { describe, expect, it } from 'vitest';
import { loadSharePref, planShare, saveSharePref } from '../src/lib/sharepref';

const link = { url: 'https://example.com/a', title: 'A page' };
const yes = () => true;
const no = () => false;

describe('what to do with something just shared', () => {
  it('saves straight to the default list when one is chosen and usable', () => {
    expect(planShare({ listId: 'L1', ask: false }, link, yes)).toEqual({ kind: 'save', listId: 'L1' });
  });

  it('asks when nothing has been chosen', () => {
    expect(planShare(null, link, yes)).toEqual({ kind: 'ask', preselect: '', reason: 'none' });
    expect(planShare({ listId: '', ask: false }, link, yes)).toEqual({ kind: 'ask', preselect: '', reason: 'none' });
  });

  it('asks when the person asked to be asked, with the default ready as the first choice', () => {
    expect(planShare({ listId: 'L1', ask: true }, link, yes)).toEqual({ kind: 'ask', preselect: 'L1', reason: 'asked' });
    expect(planShare({ listId: '', ask: true }, link, yes)).toEqual({ kind: 'ask', preselect: '', reason: 'asked' });
  });

  it('asks, and says why, when the default list can no longer be added to', () => {
    expect(planShare({ listId: 'L1', ask: false }, link, no)).toEqual({ kind: 'ask', preselect: '', reason: 'unavailable' });
    expect(planShare({ listId: 'L1', ask: true }, link, no)).toEqual({ kind: 'ask', preselect: '', reason: 'asked' }); // nothing to preselect
  });

  it('asks when there is nothing to save, even with a default, so the person can type something', () => {
    expect(planShare({ listId: 'L1', ask: false }, { url: '', title: '' }, yes)).toEqual({ kind: 'ask', preselect: 'L1', reason: 'nothing-to-save' });
    expect(planShare({ listId: 'L1', ask: false }, { url: '', title: '   ' }, yes).kind).toBe('ask');
  });

  it('a title alone, or a link alone, is enough to save', () => {
    expect(planShare({ listId: 'L1', ask: false }, { url: '', title: 'Buy milk' }, yes).kind).toBe('save');
    expect(planShare({ listId: 'L1', ask: false }, { url: 'https://example.com', title: '' }, yes).kind).toBe('save');
  });

  it('asks the checker about the chosen list only', () => {
    const asked: string[] = [];
    planShare({ listId: 'L1', ask: false }, link, (id) => (asked.push(id), true));
    expect(asked).toEqual(['L1']);
  });
});

describe('the copy of the choice kept on this device', () => {
  const store = () => {
    const m = new Map<string, string>();
    return { m, getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
  };

  it('is unknown until it has been saved, then remembered per person', () => {
    const s = store();
    expect(loadSharePref('u1', s)).toBeNull();
    saveSharePref('u1', { listId: 'L1', ask: true }, s);
    saveSharePref('u2', { listId: 'L2', ask: false }, s);
    expect(loadSharePref('u1', s)).toEqual({ listId: 'L1', ask: true });
    expect(loadSharePref('u2', s)).toEqual({ listId: 'L2', ask: false });
  });

  it('treats a damaged copy as unknown, and fills in missing parts', () => {
    for (const bad of ['{nope', 'null', '5', '"x"']) {
      const s = store();
      s.m.set('todone.sharepref.u', bad);
      expect(loadSharePref('u', s), bad).toBeNull();
    }
    const s = store();
    s.m.set('todone.sharepref.u', '{"listId": 7}');
    expect(loadSharePref('u', s)).toEqual({ listId: '', ask: false });
  });

  it('carries on when storage is blocked or missing', () => {
    const broken = {
      getItem: () => {
        throw new Error('blocked');
      },
      setItem: () => {
        throw new Error('blocked');
      },
    };
    expect(loadSharePref('u', broken)).toBeNull();
    expect(() => saveSharePref('u', { listId: '', ask: false }, broken)).not.toThrow();
    expect(loadSharePref('u', undefined)).toBeNull();
    expect(() => saveSharePref('u', { listId: '', ask: false }, undefined)).not.toThrow();
  });
});
