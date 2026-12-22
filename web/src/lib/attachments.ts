// Getting a file ready to attach, and describing one. The server never changes a file (it keeps exactly the bytes it is
// sent, under their SHA-256), so anything done to a picture is done here before it goes: a photo larger than MAX_SIDE is
// scaled down, a JPEG is re-drawn (which also drops its EXIF, where a camera puts the place it was taken), and a small
// thumbnail is made for lists. A screenshot, which is usually smaller, is sent untouched.

export const MAX_SIDE = 2560;
export const THUMB_SIDE = 320;

/** What the browser can do with pictures, so the rest can be tested without a browser. */
export interface ImageOps {
  /** Decode a picture, turned the way it was taken (EXIF orientation applied); null if it is not one we can read. */
  decode(blob: Blob): Promise<{ width: number; height: number; close?: () => void } | null>;
  /** The picture drawn no larger than `side` pixels on its longest edge, encoded as `type` (null if it cannot be). */
  draw(blob: Blob, side: number, type: string, quality: number): Promise<Blob | null>;
}

export interface Prepared {
  blob: Blob;
  thumb: Blob | null;
  mime: string;
  sha: string;
}

/** The SHA-256 of a blob, as lower-case hex. */
export async function sha256Hex(blob: Blob): Promise<string> {
  const buf = await blobBytes(blob);
  const digest = await crypto.subtle.digest('SHA-256', buf);
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, '0')).join('');
}

function blobBytes(blob: Blob): Promise<ArrayBuffer> {
  if (typeof blob.arrayBuffer === 'function') return blob.arrayBuffer();
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(r.result as ArrayBuffer);
    r.onerror = () => reject(r.error);
    r.readAsArrayBuffer(blob);
  });
}

const isImage = (mime: string): boolean => /^image\/(png|jpeg|webp)$/.test(mime);

/**
 * Get a file ready to send. Returns what to send (never more than it was, except that a JPEG may be re-encoded), its thumbnail
 * if it is a picture we can read, and its hash. A GIF is left alone (it may be animated), and so is anything that is not a
 * picture.
 */
export async function prepare(file: File, ops: ImageOps | null): Promise<Prepared> {
  let blob: Blob = file;
  let mime = file.type || guessMime(file.name);
  let thumb: Blob | null = null;
  if (ops && isImage(mime)) {
    const img = await ops.decode(file).catch(() => null);
    if (img) {
      const big = Math.max(img.width, img.height) > MAX_SIDE;
      if (big || mime === 'image/jpeg') {
        // A big picture is scaled; a JPEG is re-drawn at its own size so it loses its metadata. Either way keep the result
        // only if it is a picture and (when it was only re-drawn) not much bigger than it was.
        const type = mime === 'image/jpeg' ? 'image/jpeg' : mime === 'image/webp' ? 'image/webp' : 'image/png';
        const out = await ops.draw(file, MAX_SIDE, type, 0.9).catch(() => null);
        if (out && out.size > 0 && (big || out.size <= file.size * 1.5)) {
          blob = out;
          mime = type;
        }
      }
      thumb = await ops.draw(file, THUMB_SIDE, 'image/jpeg', 0.7).catch(() => null);
      img.close?.();
    }
  }
  return { blob, thumb, mime, sha: await sha256Hex(blob) };
}

const MIMES: Record<string, string> = {
  png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', webp: 'image/webp', pdf: 'application/pdf',
  txt: 'text/plain', csv: 'text/csv', zip: 'application/zip', doc: 'application/msword', json: 'application/json', md: 'text/markdown',
};

/** A type from the file's extension, for when the browser did not say. */
export function guessMime(name: string): string {
  const ext = name.includes('.') ? name.slice(name.lastIndexOf('.') + 1).toLowerCase() : '';
  return MIMES[ext] ?? 'application/octet-stream';
}

export type Kind = 'image' | 'pdf' | 'file';

/** How the app shows an attachment: a picture opens in the viewer, a PDF in the browser's own, anything else downloads. */
export function kindOf(mime: string): Kind {
  if (/^image\/(png|jpeg|gif|webp)$/.test(mime)) return 'image';
  if (mime === 'application/pdf') return 'pdf';
  return 'file';
}

/** "1.2 MB", "340 KB", "12 B". */
export function sizeLabel(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${Math.round(n / 1024)} KB`;
  const mb = n / (1024 * 1024);
  return `${mb >= 10 ? Math.round(mb) : Math.round(mb * 10) / 10} MB`;
}

/** The browser's own picture tools (null where there are none, as under test or in an old browser). */
export function browserImageOps(): ImageOps | null {
  if (typeof createImageBitmap !== 'function' || typeof document === 'undefined') return null;
  return {
    async decode(blob) {
      try {
        return await createImageBitmap(blob, { imageOrientation: 'from-image' });
      } catch {
        return null;
      }
    },
    async draw(blob, side, type, quality) {
      const bmp = await createImageBitmap(blob, { imageOrientation: 'from-image' });
      try {
        const scale = Math.min(1, side / Math.max(bmp.width, bmp.height));
        const w = Math.max(1, Math.round(bmp.width * scale));
        const h = Math.max(1, Math.round(bmp.height * scale));
        const canvas = document.createElement('canvas');
        canvas.width = w;
        canvas.height = h;
        const ctx = canvas.getContext('2d');
        if (!ctx) return null;
        if (type === 'image/jpeg') {
          ctx.fillStyle = '#fff'; // a transparent picture becomes white, not black
          ctx.fillRect(0, 0, w, h);
        }
        ctx.drawImage(bmp, 0, 0, w, h);
        return await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, type, quality));
      } finally {
        bmp.close();
      }
    },
  };
}
