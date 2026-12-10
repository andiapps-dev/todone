import { describe, expect, it } from 'vitest';
// The extension is plain JavaScript (no build step), so it is imported as is.
import { buildPayload, isOlder, isSavable, normalizeServer, pageToDraft, pickCategory, planSave, tidy } from '../public/extension/lib.js';

describe('the extension: connecting', () => {
  it('turns whatever was typed into a server address', () => {
    expect(normalizeServer('todone.example.org')).toBe('https://todone.example.org');
    expect(normalizeServer('  https://todone.example.org/  ')).toBe('https://todone.example.org');
    expect(normalizeServer('http://192.168.1.5:8110/x/y')).toBe('http://192.168.1.5:8110');
    expect(normalizeServer('')).toBe('');
    expect(normalizeServer('javascript:alert(1)')).toBe('');
    expect(normalizeServer('ftp://example.com')).toBe('');
  });

  it('knows when a newer version is available', () => {
    expect(isOlder('1.0.0', '1.0.1')).toBe(true);
    expect(isOlder('1.9.0', '1.10.0')).toBe(true); // numbers, not text
    expect(isOlder('1.0.0', '1.0.0')).toBe(false);
    expect(isOlder('2.0.0', '1.9.9')).toBe(false);
    expect(isOlder('1.0', '1.0.1')).toBe(true);
  });
});

describe('the extension: what gets saved', () => {
  it('only offers to save ordinary web pages', () => {
    expect(isSavable('https://www.reddit.com/r/x/comments/1')).toBe(true);
    expect(isSavable('http://192.168.1.5/page')).toBe(true);
    for (const u of ['chrome://extensions', 'chrome-extension://abc/popup.html', 'about:blank', 'file:///home/x.html', 'https://chromewebstore.google.com/detail/x', 'not a url', '']) {
      expect(isSavable(u), u).toBe(false);
    }
  });

  it('prefers what you selected over the page description, and tidies it', () => {
    const tab = { title: 'Tab title', url: 'https://example.com/a' };
    const page = { title: 'Page title', url: 'https://example.com/canon', description: 'A long\n\n  description', selection: '' };
    expect(pageToDraft(page, tab)).toEqual({ title: 'Page title', url: 'https://example.com/canon', summary: 'A long description' });
    expect(pageToDraft({ ...page, selection: 'the bit I cared about' }, tab).summary).toBe('the bit I cared about');
  });

  it('falls back to the tab when the page could not be read', () => {
    expect(pageToDraft(null, { title: 'A PDF', url: 'https://example.com/x.pdf' })).toEqual({ title: 'A PDF', url: 'https://example.com/x.pdf', summary: '' });
  });

  it('caps long text without cutting words in half badly', () => {
    expect(tidy('x'.repeat(2000), 100).length).toBeLessThanOrEqual(100);
    expect(tidy('  hello   world ', 50)).toBe('hello world');
  });

  it('asks for exactly one of an existing list or a new one', () => {
    const draft = { title: 'T', url: 'https://example.com/', summary: 'S' };
    expect(buildPayload(draft, { listId: 'abc' })).toEqual({ url: 'https://example.com/', title: 'T', summary: 'S', listId: 'abc' });
    expect(buildPayload(draft, { newList: '  Watch later ' })).toEqual({ url: 'https://example.com/', title: 'T', summary: 'S', newList: 'Watch later' });
    expect('listId' in buildPayload(draft, { newList: 'X', listId: 'abc' })).toBe(false);
  });
});

describe('the extension: save straight to the default list, or ask', () => {
  const lists = [{ id: 'a', name: 'Reading' }, { id: 'b', name: 'Watch later' }];

  it('saves straight to the default list when one is chosen and the person does not want to be asked', () => {
    expect(planSave({ lists, defaultList: 'b', ask: false }, 'a')).toEqual({ mode: 'quick', listId: 'b', selected: 'b' });
  });

  it('asks when told to ask each time, with the default already picked', () => {
    expect(planSave({ lists, defaultList: 'b', ask: true }, 'a')).toEqual({ mode: 'form', listId: '', selected: 'b' });
  });

  it('asks when no default is chosen, starting from the list used last time', () => {
    expect(planSave({ lists, defaultList: '', ask: false }, 'a')).toEqual({ mode: 'form', listId: '', selected: 'a' });
    expect(planSave({ lists, defaultList: '', ask: false }, 'gone')).toEqual({ mode: 'form', listId: '', selected: '' });
    expect(planSave({ lists, defaultList: '', ask: false }, undefined)).toEqual({ mode: 'form', listId: '', selected: '' });
  });

  it('never saves to a list that is not among the places it can save to', () => {
    // The server already leaves out a default the person has lost; this is the extension's own check.
    expect(planSave({ lists, defaultList: 'zzz', ask: false }, 'a')).toEqual({ mode: 'form', listId: '', selected: 'a' });
  });

  it('copes with an older server that says nothing about a default', () => {
    expect(planSave({ lists }, 'b')).toEqual({ mode: 'form', listId: '', selected: 'b' });
    expect(planSave({}, 'b')).toEqual({ mode: 'form', listId: '', selected: '' });
    expect(planSave(undefined, undefined)).toEqual({ mode: 'form', listId: '', selected: '' });
    expect(planSave({ lists: 'nope' }, 'b').mode).toBe('form');
  });
});

describe('the extension: which category a save starts in', () => {
  const inbox = { id: 'i', name: 'Inbox', categories: [{ id: 'r', name: 'To review' }, { id: 'l', name: 'Look at later' }] };

  it('starts in Look at later (any case) when the list has one and nothing was chosen before', () => {
    expect(pickCategory(inbox, {})).toBe('l');
    expect(pickCategory({ id: 'x', categories: [{ id: 'q', name: ' LOOK AT LATER ' }] }, undefined)).toBe('q');
  });

  it('starts in no category when the list has no Look at later', () => {
    expect(pickCategory({ id: 'x', categories: [{ id: 'q', name: 'Produce' }] }, {})).toBe('');
    expect(pickCategory({ id: 'x' }, {})).toBe('');
    expect(pickCategory(undefined, {})).toBe('');
  });

  it('remembers what was chosen last in that list, including no category, and forgets a deleted one', () => {
    expect(pickCategory(inbox, { i: 'r' })).toBe('r');
    expect(pickCategory(inbox, { i: '' })).toBe('');
    expect(pickCategory(inbox, { i: 'deleted' })).toBe('l');
    expect(pickCategory(inbox, { other: 'r' })).toBe('l');
  });

  it('sends a category only with an existing list', () => {
    const draft = { title: 'T', url: 'https://example.com/', summary: 'S' };
    expect(buildPayload(draft, { listId: 'i', categoryId: 'l' })).toEqual({ ...draft, listId: 'i', categoryId: 'l' });
    expect('categoryId' in buildPayload(draft, { listId: 'i', categoryId: '' })).toBe(false);
    expect('categoryId' in buildPayload(draft, { newList: 'New', categoryId: 'l' })).toBe(false);
  });
});
