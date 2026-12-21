// The tests that run against the real server share one database. A person's lists are all they see, so two test files
// signing in as the same person see each other's lists, and a test that expects exactly its own list fails whenever the
// two files happen to run at the same moment. That was the cause of the "flaky" engine tests; this keeps each live user
// to one file.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

/** Which files use each live test user (device('x'), open('x'), USERS.x, USERS['x']). */
export function usersByFile(files: Record<string, string>): Map<string, string[]> {
  const out = new Map<string, Set<string>>();
  for (const [file, text] of Object.entries(files)) {
    for (const m of text.matchAll(/\b(?:device|open)\(\s*'([a-z]+)'|USERS\.([a-z]+)\b|USERS\[\s*'([a-z]+)'\s*\]/g)) {
      const name = m[1] ?? m[2] ?? m[3];
      if (!out.has(name)) out.set(name, new Set());
      out.get(name)!.add(file);
    }
  }
  return new Map([...out].map(([k, v]) => [k, [...v].sort()]));
}

describe('people the tests sign in as on the real server', () => {
  it('finds a person two files share', () => {
    const shared = usersByFile({ 'a.test.ts': "await device('sam')", 'b.test.ts': 'USERS.sam.token', 'c.test.ts': "open('kim')" });
    expect(shared.get('sam')).toEqual(['a.test.ts', 'b.test.ts']);
    expect(shared.get('kim')).toEqual(['c.test.ts']);
  });

  it('are each used by one file', () => {
    const dir = join(__dirname);
    const files: Record<string, string> = {};
    for (const f of readdirSync(dir)) if (f.endsWith('.test.ts') && f !== 'liveusers.test.ts') files[f] = readFileSync(join(dir, f), 'utf8');
    const shared = [...usersByFile(files)].filter(([, fs]) => fs.length > 1).map(([name, fs]) => `${name}: ${fs.join(', ')}`);
    expect(shared, 'give each test file its own users in test-web.sh').toEqual([]);
  });
});
