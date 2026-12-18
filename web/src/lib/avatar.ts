// The picture a person chooses for themselves: cut to a centred square and shrunk on their own device, so what is
// sent (and kept) is a few KB, never a camera's original.

export const AVATAR_PX = 128;

/** The square (left, top, side) to cut from the middle of a picture of this size. */
export function centreSquare(w: number, h: number): { sx: number; sy: number; side: number } {
  const side = Math.min(w, h);
  return { sx: Math.floor((w - side) / 2), sy: Math.floor((h - side) / 2), side };
}

/** A chosen image file as a small square JPEG; rejects (with words for the person) if it is not a picture. */
export async function squareJpeg(file: Blob, px = AVATAR_PX): Promise<Blob> {
  let bmp: ImageBitmap;
  try {
    bmp = await createImageBitmap(file);
  } catch {
    throw new Error('That file is not a picture ToDone can read. Try a JPEG or PNG.');
  }
  const { sx, sy, side } = centreSquare(bmp.width, bmp.height);
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = px;
  const ctx = canvas.getContext('2d');
  if (!ctx) throw new Error('This browser cannot resize pictures.');
  ctx.fillStyle = '#fff'; // a transparent PNG becomes white, not black, in a JPEG
  ctx.fillRect(0, 0, px, px);
  ctx.drawImage(bmp, sx, sy, side, side, 0, 0, px, px);
  bmp.close?.();
  const out = await new Promise<Blob | null>((r) => canvas.toBlob(r, 'image/jpeg', 0.85));
  if (!out) throw new Error('Could not make the picture smaller.');
  return out;
}
