// @vitest-environment jsdom
// Where a notification's link lands: the task itself, ready to act on (reported: it showed the list).
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
const worker = new EventTarget() as EventTarget & { ready: Promise<null> };
worker.ready = Promise.resolve(null);
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function health() {
  Object.defineProperty(navigator, 'serviceWorker', { value: worker, configurable: true });
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Health');
  const mri = e.addTask(list, 'MRI')!;
  const call = e.addTask(list, 'Call the imaging centre', { parent: mri })!;
  await ui.settle();
  return { e, list, mri, call };
}
const shown = () => ui.$<HTMLTextAreaElement>('.sheet .sheet-title')?.value ?? null;

describe('following a notification link', () => {
  it('opens the details of the item under another task, with that task behind it', async () => {
    const t = await health();
    await ui.go(`#/l/${t.list}/t/${t.call}`);
    expect(shown()).toBe('Call the imaging centre');
    expect(ui.$('.zoom-title')!.textContent).toBe('MRI');
  });

  it('opens a task at the top of a list the same way', async () => {
    const t = await health();
    await ui.go(`#/l/${t.list}/t/${t.mri}`);
    expect(shown()).toBe('MRI');
  });

  it('closes back to where the item is', async () => {
    const t = await health();
    await ui.go(`#/l/${t.list}/t/${t.call}`);
    await ui.click(ui.$('.sheet-close'));
    expect(ui.$('.sheet')).toBeNull();
    expect(ui.$$('li.task .title').map((x) => x.textContent)).toEqual(['Call the imaging centre']);
  });

  it('goes there when the service worker asks an open app to', async () => {
    const t = await health();
    await ui.go('#/today');
    worker.dispatchEvent(new MessageEvent('message', { data: { type: 'open', url: `/#/l/${t.list}/t/${t.call}` } }));
    await ui.go(location.hash);
    expect(shown()).toBe('Call the imaging centre');
  });

  it('ignores a request to go anywhere outside the app', async () => {
    await health();
    await ui.go('#/today');
    for (const url of ['https://example.com/#/l/x', 'javascript:alert(1)', '//example.com', 42]) {
      worker.dispatchEvent(new MessageEvent('message', { data: { type: 'open', url } }));
    }
    await ui.settle();
    expect(location.hash).toBe('#/today');
  });
});
