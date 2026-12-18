// @vitest-environment jsdom
// The picture in the round account button: shown when there is one, the initial when there is not, chosen and removed in Settings.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { centreSquare } from '../../src/lib/avatar';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const q = (sel: string) => ui.$(sel)!;
const sam = { id: 'u-sam', username: 'sam', displayName: 'Sam' };

describe('centreSquare', () => {
  it('cuts the middle of a wide, a tall and a square picture', () => {
    expect(centreSquare(400, 200)).toEqual({ sx: 100, sy: 0, side: 200 });
    expect(centreSquare(200, 301)).toEqual({ sx: 0, sy: 50, side: 200 });
    expect(centreSquare(64, 64)).toEqual({ sx: 0, sy: 0, side: 64 });
  });
});

describe('the account button', () => {
  it('shows the initial when there is no picture', async () => {
    ui = await boot({ user: sam });
    const btn = q('button[aria-label="Account"]');
    expect(btn.textContent!.trim()).toBe('S');
    expect(btn.querySelector('img')).toBeNull();
  });

  it('shows the picture, at an address that changes when the picture does', async () => {
    ui = await boot({ user: { ...sam, avatarV: 1234 } as typeof sam });
    const img = q('button[aria-label="Account"] img.avatar-img') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe('/api/me/avatar?v=1234');
  });

  it('falls back to the initial if the picture cannot be loaded', async () => {
    ui = await boot({ user: { ...sam, avatarV: 1 } as typeof sam });
    q('button[aria-label="Account"] img').dispatchEvent(new Event('error'));
    await ui.settle();
    expect(q('button[aria-label="Account"]').textContent!.trim()).toBe('S');
  });
});

describe('choosing a picture in Settings', () => {
  function stubPictures() {
    vi.stubGlobal('createImageBitmap', vi.fn(async () => ({ width: 300, height: 200, close() {} })));
    const ctx = { fillRect: vi.fn(), drawImage: vi.fn(), fillStyle: '' };
    HTMLCanvasElement.prototype.getContext = vi.fn(() => ctx) as never;
    HTMLCanvasElement.prototype.toBlob = function (cb: BlobCallback) {
      cb(new Blob(['jpeg'], { type: 'image/jpeg' }));
    } as never;
    return ctx;
  }

  it('sends a small square JPEG, then shows the new picture', async () => {
    const ctx = stubPictures();
    ui = await boot({
      user: sam,
      setup: (server) => server.on('/api/me/avatar', (_b, method) => (method === 'PUT' ? { json: { ...sam, avatarV: 99 } } : undefined)),
    });
    await ui.go('#/settings');
    await ui.settle();
    const input = q('section[aria-label="Your picture"] input[type="file"]') as HTMLInputElement;
    Object.defineProperty(input, 'files', { value: [new File(['x'], 'me.png', { type: 'image/png' })], configurable: true });
    input.dispatchEvent(new Event('change', { bubbles: true }));
    await new Promise((r) => setTimeout(r, 20));
    await ui.settle();

    expect(ctx.drawImage).toHaveBeenCalledWith(expect.anything(), 50, 0, 200, 200, 0, 0, 128, 128); // the middle, 200 px square
    expect(ui.$$('section[aria-label="Your picture"] img.avatar-img').length).toBe(1);
    expect(q('section[aria-label="Your picture"] img.avatar-img').getAttribute('src')).toBe('/api/me/avatar?v=99');
    expect(q('section[aria-label="Your picture"]').textContent).toContain('Remove picture');
    await ui.go('#/');
    await ui.settle();
    expect(q('button[aria-label="Account"] img.avatar-img').getAttribute('src')).toBe('/api/me/avatar?v=99');
    expect(JSON.parse(localStorage.getItem('todone.user')!).avatarV).toBe(99); // still there when started offline
  });

  it('says so when the file is not a picture, and changes nothing', async () => {
    vi.stubGlobal('createImageBitmap', vi.fn(async () => { throw new Error('bad'); }));
    ui = await boot({ user: sam });
    await ui.go('#/settings');
    await ui.settle();
    const input = q('section[aria-label="Your picture"] input[type="file"]') as HTMLInputElement;
    Object.defineProperty(input, 'files', { value: [new File(['x'], 'notes.txt')], configurable: true });
    input.dispatchEvent(new Event('change', { bubbles: true }));
    await new Promise((r) => setTimeout(r, 20));
    await ui.settle();
    expect(q('section[aria-label="Your picture"] [role="alert"]').textContent).toContain('not a picture');
    expect(ui.server.calls.some((c) => c.method === 'PUT' && c.path === '/api/me/avatar')).toBe(false);
  });

  it('removes the picture', async () => {
    ui = await boot({
      user: { ...sam, avatarV: 5 } as typeof sam,
      setup: (server) => server.on('/api/me/avatar', (_b, method) => (method === 'DELETE' ? { status: 204 } : undefined)),
    });
    await ui.go('#/settings');
    await ui.settle();
    const remove = [...ui.$$('section[aria-label="Your picture"] button')].find((b) => b.textContent === 'Remove picture')!;
    await ui.click(remove);
    await ui.settle();
    expect(ui.server.calls.some((c) => c.method === 'DELETE' && c.path === '/api/me/avatar')).toBe(true);
    expect(q('section[aria-label="Your picture"] .avatar-big').textContent!.trim()).toBe('S'); // the initial is back
    expect(q('section[aria-label="Your picture"] img')).toBeNull();
  });
});
