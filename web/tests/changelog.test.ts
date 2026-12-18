import { describe, expect, it } from 'vitest';
import { parseChangelog, pieces } from '../src/lib/changelog';

const MD = `# Changelog

Intro paragraph that is not a release.

## [1.2.0] — 2026-12-18 — Big things

- **First.** It does a thing
  over two lines.
- Second, with \`code\`.

## [1.1.0] — 2026-12-01

- Older.

## [1.0.0]
`;

describe('the release notes as releases', () => {
  it('reads each release with its date, title and notes, joining a note over lines', () => {
    const r = parseChangelog(MD);
    expect(r.map((x) => x.version)).toEqual(['1.2.0', '1.1.0', '1.0.0']);
    expect(r[0]).toEqual({ version: '1.2.0', date: '2026-12-18', title: 'Big things', notes: ['**First.** It does a thing over two lines.', 'Second, with `code`.'] });
    expect(r[1]).toMatchObject({ date: '2026-12-01', title: '', notes: ['Older.'] });
    expect(r[2]).toMatchObject({ date: '', notes: [] });
    expect(parseChangelog('nothing here')).toEqual([]);
  });
  it('splits bold and code out of a note without making HTML', () => {
    expect(pieces('**Bold.** then `code` and <b>plain</b>')).toEqual([
      { text: 'Bold.', bold: true },
      { text: ' then ' },
      { text: 'code', code: true },
      { text: ' and <b>plain</b>' },
    ]);
    expect(pieces('')).toEqual([]);
    expect(pieces('**')).toEqual([{ text: '**' }]);
  });
});
