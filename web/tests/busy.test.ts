// A "too many requests" answer means later: nothing may be thrown away because of it.
import 'fake-indexeddb/auto';
import { describe, expect, it } from 'vitest';
import { Api, HttpError, NetworkError } from '../src/lib/api';
import { Engine } from '../src/lib/engine';
import { flushSays, say, SayQueue } from '../src/lib/say';

const answering = (status: number) => new Api({ base: 'http://x.test', fetch: async () => new Response(JSON.stringify({ error: 'slow down' }), { status }) });
const store = () => {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) };
};

describe.each([429, 408])('a %i answer', (status) => {
  it('is treated as being unable to send, not as a refusal', async () => {
    await expect(answering(status).push([])).rejects.toBeInstanceOf(NetworkError);
  });

  it('keeps unsent changes', async () => {
    const e = await Engine.open({ api: answering(status), dbName: `busy-${status}-${Date.now()}`, userId: 'u' });
    e.addTask(e.createList('L'), 'still here');
    await e.sync();
    expect([e.status.pending > 0, e.unsaved()]).toEqual([true, []]);
    e.close();
  });

  it('keeps a spoken sentence for later', async () => {
    const queue = new SayQueue(store(), 'k');
    expect((await say(answering(status), queue, 'add milk', '')).kind).toBe('queued');
    await flushSays(answering(status), queue);
    expect(queue.all()).toHaveLength(1);
  });
});

it('a real refusal is still a refusal', async () => {
  await expect(answering(400).push([])).rejects.toBeInstanceOf(HttpError);
});
