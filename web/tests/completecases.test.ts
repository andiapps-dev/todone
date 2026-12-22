// The scenarios the server's Done button is held to (internal/store/complete_test.go reads the same file): what
// ticking a task does, as the app does it.
import 'fake-indexeddb/auto';
import { describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import type { TaskRepeat } from '../src/lib/recurtask';
import file from '../testdata/complete-cases.json';

type Spec = { key: string; parent?: string; repeat?: string; due?: string; every?: number; until?: string; done?: boolean; deleted?: boolean };

let n = 0;
async function engine(): Promise<Engine> {
  const api = new Api({ base: 'http://127.0.0.1:1', fetch: () => Promise.reject(new TypeError('offline')) });
  return Engine.open({ api, dbName: `cases-${process.pid}-${n++}`, userId: 'offline-test-user' });
}

describe('ticking a task', () => {
  it('has scenarios to run', () => expect(file.cases.length).toBeGreaterThanOrEqual(10));

  it.each(file.cases.map((c) => [c.name, c] as const))('%s', async (_name, c) => {
    const e = await engine();
    const list = e.createList('L');
    const ids: Record<string, string> = {};
    for (const t of c.tasks as Spec[]) {
      ids[t.key] = e.addTask(list, t.key, { parent: t.parent ? ids[t.parent] : null, due: t.due ?? null, repeat: (t.repeat ?? '') as TaskRepeat, repeatEvery: t.every ?? 1, repeatUntil: t.until ?? null })!;
    }
    // Ticks and deletions last, since adding under a ticked task would reopen it.
    for (const t of c.tasks as Spec[]) {
      if (t.done) e.setCompleted(ids[t.key], true);
      if (t.deleted) e.deleteTask(ids[t.key]);
    }
    e.complete(ids[c.tick], true, file.today);
    for (const [key, want] of Object.entries(c.expect as unknown as Record<string, { done: boolean; due?: string }>)) {
      const got = e.task(ids[key])!;
      expect([key, got.completed, want.due ? got.due : undefined]).toEqual([key, want.done, want.due]);
    }
    e.stop();
    e.close();
  });
});
