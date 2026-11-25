import { describe, expect, it, vi } from 'vitest';
import { Api, HttpError } from '../src/lib/api';

// The client says which build it is with every request, and reports which build answered.

function api(reply: () => Response, opts: { clientBuild?: string; onServer?: (i: { build: string | null; version: string | null }) => void } = {}) {
  const seen: Record<string, string>[] = [];
  const a = new Api({
    base: 'https://todone.test',
    headers: { 'X-Test': '1' },
    ...opts,
    fetch: (async (_url: string, init: RequestInit = {}) => {
      seen.push(init.headers as Record<string, string>);
      return reply();
    }) as typeof fetch,
  });
  return { a, seen };
}
const ok = (headers: Record<string, string> = {}) => new Response(JSON.stringify({ lists: [], entities: [], removed: [] }), { status: 200, headers: { 'Content-Type': 'application/json', ...headers } });

describe('telling the server which build this is', () => {
  it('sends it with every request, alongside the other headers', async () => {
    const { a, seen } = api(() => ok(), { clientBuild: '1.9.0-abc' });
    await a.pull({});
    await a.push([]);
    await a.raw('/api/events');
    expect(seen).toHaveLength(3);
    for (const h of seen) {
      expect(h['X-ToDone-Client-Build']).toBe('1.9.0-abc');
      expect(h['X-Test']).toBe('1'); // what it was always sending is still sent
    }
  });

  it('sends nothing extra when it has no build to give (tests, tools)', async () => {
    const { a, seen } = api(() => ok());
    await a.pull({});
    expect(Object.keys(seen[0])).not.toContain('X-ToDone-Client-Build');
    expect(seen[0]['X-Test']).toBe('1');
  });

  it('a request can still set its own header, which wins', async () => {
    const { a, seen } = api(() => ok(), { clientBuild: 'one' });
    await a.raw('/x', { headers: { 'X-ToDone-Client-Build': 'two' } });
    expect(seen[0]['X-ToDone-Client-Build']).toBe('two');
  });
});

describe('hearing which build answered', () => {
  it('reports the build and release from every reply, including a refusal', async () => {
    const heard: { build: string | null; version: string | null }[] = [];
    let status = 200;
    const { a } = api(() => new Response(status === 200 ? '{}' : '{"error":"this page is out of date: reload it"}', { status, headers: { 'X-ToDone-Build': '1.9.1-new', 'X-ToDone-Version': '1.9.1', 'Content-Type': 'application/json' } }), { onServer: (i) => heard.push(i) });
    await a.pull({});
    status = 426;
    await expect(a.push([])).rejects.toBeInstanceOf(HttpError);
    expect(heard).toEqual([
      { build: '1.9.1-new', version: '1.9.1' },
      { build: '1.9.1-new', version: '1.9.1' },
    ]);
  });

  it('reports null for what the server did not say', async () => {
    const heard: unknown[] = [];
    const { a } = api(() => ok(), { onServer: (i) => heard.push(i) });
    await a.pull({});
    expect(heard).toEqual([{ build: null, version: null }]);
  });

  it('a failure in what is done with the report never fails the request', async () => {
    const { a } = api(() => ok({ 'X-ToDone-Build': 'x' }), {
      onServer: () => {
        throw new Error('the listener is broken');
      },
    });
    await expect(a.pull({})).resolves.toBeDefined();
  });

  it('is not told anything when the request itself never got an answer', async () => {
    const onServer = vi.fn();
    const a = new Api({ base: 'https://todone.test', onServer, fetch: (async () => Promise.reject(new TypeError('offline'))) as typeof fetch });
    await expect(a.pull({})).rejects.toBeDefined();
    expect(onServer).not.toHaveBeenCalled();
  });
});
