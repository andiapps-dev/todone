import { describe, expect, it } from 'vitest';
import { guessMime, kindOf, MAX_SIDE, prepare, sha256Hex, sizeLabel, THUMB_SIDE, type ImageOps } from '../src/lib/attachments';

const file = (bytes: number, name: string, type: string) => new File([new Uint8Array(bytes).fill(7)], name, { type });

/** Picture tools that record what they were asked, and answer with blobs of chosen sizes. */
function ops(dim: { width: number; height: number } | null, sizes: { shrunk?: number; thumb?: number | null } = {}): ImageOps & { drawn: { side: number; type: string }[]; closed: number } {
  const o = {
    drawn: [] as { side: number; type: string }[],
    closed: 0,
    async decode() {
      return dim ? { ...dim, close: () => void o.closed++ } : null;
    },
    async draw(_b: Blob, side: number, type: string) {
      o.drawn.push({ side, type });
      const size = side === THUMB_SIDE ? sizes.thumb : sizes.shrunk;
      return size === null || size === undefined ? null : new Blob([new Uint8Array(size)], { type });
    },
  };
  return o;
}

describe('a hash', () => {
  it('is the SHA-256 of the bytes, in lower-case hex', async () => {
    expect(await sha256Hex(new Blob(['abc']))).toBe('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
    expect(await sha256Hex(new Blob([]))).toBe('e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855');
  });
});

describe('getting a file ready', () => {
  it('sends a file that is not a picture exactly as it is, with no thumbnail', async () => {
    const f = file(500, 'notes.txt', 'text/plain');
    const p = await prepare(f, ops({ width: 9999, height: 9999 }));
    expect(p.blob).toBe(f);
    expect(p.thumb).toBeNull();
    expect(p.mime).toBe('text/plain');
    expect(p.sha).toHaveLength(64);
  });

  it('works with no picture tools at all (an old browser), sending the file as it is', async () => {
    const f = file(500, 'shot.png', 'image/png');
    const p = await prepare(f, null);
    expect(p.blob).toBe(f);
    expect(p.thumb).toBeNull();
  });

  it('leaves a screenshot alone but makes a thumbnail', async () => {
    const o = ops({ width: 1170, height: 2532 }, { thumb: 900 });
    const f = file(4000, 'Screenshot.png', 'image/png');
    const p = await prepare(f, o);
    expect(p.blob).toBe(f); // not re-drawn: it is small enough, and a PNG has nothing to strip
    expect(p.thumb!.size).toBe(900);
    expect(o.drawn).toEqual([{ side: THUMB_SIDE, type: 'image/jpeg' }]);
    expect(o.closed).toBe(1);
  });

  it('scales a picture that is too big, keeping its kind', async () => {
    for (const [type, drawn] of [['image/png', 'image/png'], ['image/webp', 'image/webp'], ['image/jpeg', 'image/jpeg']]) {
      const o = ops({ width: MAX_SIDE + 1, height: 100 }, { shrunk: 1000, thumb: 300 });
      const f = file(9000, 'big', type);
      const p = await prepare(f, o);
      expect(p.blob).not.toBe(f);
      expect(p.blob.size).toBe(1000);
      expect(p.mime).toBe(drawn);
      expect(o.drawn[0]).toEqual({ side: MAX_SIDE, type: drawn });
    }
  });

  it('re-draws a JPEG of any size, so it loses its metadata, unless that would make it much bigger', async () => {
    const f = file(8000, 'photo.jpg', 'image/jpeg');
    const redrawn = await prepare(f, ops({ width: 1000, height: 800 }, { shrunk: 6000, thumb: 100 }));
    expect(redrawn.blob.size).toBe(6000);
    const bloated = await prepare(f, ops({ width: 1000, height: 800 }, { shrunk: 20000, thumb: 100 }));
    expect(bloated.blob).toBe(f); // 20000 is over one and a half times 8000
  });

  it('keeps a picture too big to send as it is even when it grows, since that is the point', async () => {
    const f = file(1000, 'wide.png', 'image/png');
    const p = await prepare(f, ops({ width: 5000, height: 5000 }, { shrunk: 5000, thumb: null }));
    expect(p.blob.size).toBe(5000);
    expect(p.thumb).toBeNull();
  });

  it('leaves a GIF alone, whatever its size (it may move)', async () => {
    const o = ops({ width: 9000, height: 9000 }, { shrunk: 10, thumb: 10 });
    const f = file(500, 'loop.gif', 'image/gif');
    const p = await prepare(f, o);
    expect(p.blob).toBe(f);
    expect(p.thumb).toBeNull();
    expect(o.drawn).toEqual([]);
  });

  it('falls back to the file as it is when the picture cannot be read or drawn', async () => {
    const f = file(500, 'broken.jpg', 'image/jpeg');
    expect((await prepare(f, ops(null))).blob).toBe(f); // not a picture after all
    const failing: ImageOps = { decode: async () => ({ width: 10, height: 10 }), draw: async () => Promise.reject(new Error('no canvas')) };
    const p = await prepare(f, failing);
    expect(p.blob).toBe(f);
    expect(p.thumb).toBeNull();
    const empty = await prepare(f, ops({ width: 10, height: 10 }, { shrunk: 0, thumb: null }));
    expect(empty.blob).toBe(f); // an empty result is never used
  });

  it('works out the type from the name when the browser did not say', async () => {
    expect((await prepare(file(10, 'a.pdf', ''), null)).mime).toBe('application/pdf');
    expect((await prepare(file(10, 'mystery', ''), null)).mime).toBe('application/octet-stream');
  });
});

describe('describing a file', () => {
  it('guesses a type from a name', () => {
    expect(guessMime('A.PNG')).toBe('image/png');
    expect(guessMime('report.final.pdf')).toBe('application/pdf');
    expect(guessMime('noextension')).toBe('application/octet-stream');
    expect(guessMime('archive.tar.zzz')).toBe('application/octet-stream');
  });
  it('says how it is shown', () => {
    expect(kindOf('image/png')).toBe('image');
    expect(kindOf('image/webp')).toBe('image');
    expect(kindOf('image/svg+xml')).toBe('file'); // can run script: never shown in the page
    expect(kindOf('application/pdf')).toBe('pdf');
    expect(kindOf('text/html')).toBe('file');
    expect(kindOf('')).toBe('file');
  });
  it('gives sizes in words', () => {
    expect([0, 12, 1023, 1024, 340 * 1024, 1024 * 1024, 1.5 * 1024 * 1024, 25 * 1024 * 1024].map(sizeLabel)).toEqual(['0 B', '12 B', '1023 B', '1 KB', '340 KB', '1 MB', '1.5 MB', '25 MB']);
  });
});
