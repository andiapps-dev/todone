import { describe, expect, it } from 'vitest';
import { accessText, eventText, fromText, listsText } from '../src/lib/keys';

describe('what a key may do, and what happened to it, in words', () => {
  it('names the access', () => {
    expect(accessText(['write'])).toBe('Read and write');
    expect(accessText(['read'])).toBe('Read only');
    expect(accessText(['read', 'capture'])).toBe('Read only, and save links and tasks');
    expect(accessText(['capture'])).toBe('Save links and tasks');
    expect(accessText(undefined)).toBe('Save links and tasks');
  });

  it('says each kind of event, and does not hide one it does not know', () => {
    const e = (event: string) => eventText({ event, keyLabel: 'Backup', scopes: ['read'] });
    expect(e('created')).toBe('Created “Backup” (Read only)');
    expect(e('first_used')).toBe('First used “Backup” (Read only)');
    expect(e('deleted')).toBe('Revoked “Backup” (Read only)');
    expect(e('renamed')).toBe('Renamed “Backup” (Read only)');
    expect(e('rotated')).toBe('Replaced the secret of “Backup” (Read only)');
    expect(e('revoked_by_admin')).toBe('Ended by an administrator: “Backup” (Read only)');
    expect(e('something_new')).toBe('something_new “Backup” (Read only)');
  });

  it('says where from, with what, or nothing', () => {
    expect(fromText('203.0.113.7', 'curl/8.5')).toBe('from 203.0.113.7 · curl/8.5');
    expect(fromText('203.0.113.7', '')).toBe('from 203.0.113.7');
    expect(fromText('', 'curl/8.5')).toBe('curl/8.5');
    expect(fromText('', '')).toBe('');
    const browser = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159 Safari/537.36';
    expect(fromText('1.2.3.4', browser)).toBe('from 1.2.3.4 · Mozilla/5.0 (X11; Linux x86_64) AppleWeb…');
  });
});

describe('which lists a key may use, in words', () => {
  it('says all, names the lists, and counts the ones that are gone', () => {
    const names = { a: 'Home', b: 'Work' };
    expect(listsText(null, names)).toBe('All lists');
    expect(listsText(undefined, names)).toBe('All lists');
    expect(listsText(['a', 'b'], names)).toBe('Home, Work');
    expect(listsText(['a', 'zzz'], names)).toBe('Home, 1 removed');
    expect(listsText([], names)).toBe('No lists');
  });
});
