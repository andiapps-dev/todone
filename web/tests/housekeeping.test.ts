// This device's own housekeeping: emptying the Trash, noticing that saving fails, and what is accepted.
import 'fake-indexeddb/auto';
import { describe, expect, it } from 'vitest';
import { Api } from '../src/lib/api';
import { Engine } from '../src/lib/engine';

const DAY = 86_400_000;
const LIST = '11111111-1111-4111-8111-111111111111';
const TASK = '22222222-2222-4222-8222-222222222222';
const stamp = (ms: number) => `${ms.toString(16).padStart(13, '0')}-0000-slowphone`;
let n = 0;

/** A device that has just pulled one deleted task, stamped (and perhaps received by the server) so long ago. */
async function pulled(stampedDaysAgo: number, receivedDaysAgo?: number): Promise<Record<string, unknown>> {
  const now = Date.now();
  const old = stamp(now - stampedDaysAgo * DAY);
  const received = receivedDaysAgo === undefined ? {} : { at: now - receivedDaysAgo * DAY };
  const reply = {
    lists: [{ id: LIST, owner: { userId: 'u', username: 'u', displayName: 'U', role: 'owner' }, role: 'owner', version: 1, members: [] }],
    entities: [
      { type: 'list', id: LIST, listId: LIST, rev: 1, fields: { name: { value: 'L', stamp: old } } },
      {
        type: 'task',
        id: TASK,
        listId: LIST,
        rev: 1,
        fields: {
          list_id: { value: LIST, stamp: old },
          parent_id: { value: null, stamp: old },
          title: { value: 'keep me', stamp: old },
          position: { value: 'V', stamp: old },
          deleted: { value: true, stamp: old, ...received },
          trashed: { value: true, stamp: old },
        },
      },
    ],
    removed: [],
  };
  const api = new Api({ base: 'http://x.test', fetch: async (url) => new Response(JSON.stringify(String(url).endsWith('/pull') ? reply : { results: [] })) });
  const e = await Engine.open({ api, dbName: `house-${n++}-${now}`, userId: 'u' });
  await e.sync();
  const rows = (e as unknown as { rows: Map<string, { fields: Record<string, unknown> }> }).rows;
  const fields = rows.get(`task/${TASK}`)!.fields;
  e.close();
  return fields;
}

describe('emptying the Trash on this device', () => {
  it('goes by when the server heard of the deletion, if that is later than the deleting device says', async () => {
    expect(await pulled(90, 1)).toHaveProperty('title');
  });
  it('empties what both say is old', async () => {
    expect(await pulled(90, 40)).not.toHaveProperty('title');
  });
  it('goes by the stamp for deletions from before the server noted the time', async () => {
    expect(await pulled(90)).not.toHaveProperty('title');
    expect(await pulled(5)).toHaveProperty('title');
  });
});

describe('when saving on the device fails', () => {
  it('is remembered, even after later saves work', async () => {
    const api = new Api({ base: 'http://x.test', fetch: () => Promise.reject(new TypeError('offline')) });
    const e = await Engine.open({ api, dbName: `full-${Date.now()}`, userId: 'u' });
    expect(e.saveFailed).toBe(false);
    const db = (e as unknown as { db: { write: (b: unknown) => Promise<void> } }).db;
    const real = db.write.bind(db);
    db.write = () => Promise.reject(new Error('QuotaExceededError'));
    const list = e.createList('Full');
    await e.flush();
    expect(e.saveFailed).toBe(true);
    db.write = real;
    e.addTask(list, 'saved fine');
    await e.sync();
    expect(e.saveFailed).toBe(true);
    e.close();
  });
});
