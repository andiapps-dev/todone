// The arithmetic behind the picture viewer: how a picture is fitted to the screen, zoomed about a point, and kept from
// being dragged away. Pure, so it is tested without a browser. Positions are measured from the middle of the viewport.

export interface View {
  /** 1 is "fits the screen"; more is zoomed in. */
  scale: number;
  /** How far the picture's middle has been dragged from the viewport's middle. */
  x: number;
  y: number;
}
export interface Size {
  w: number;
  h: number;
}

export const MIN_SCALE = 1;
export const MAX_SCALE = 8;
export const FRESH: View = { scale: 1, x: 0, y: 0 };

const clamp = (n: number, lo: number, hi: number): number => Math.min(hi, Math.max(lo, n));

/** The size a picture takes up once it is turned (a quarter turn swaps its sides). */
export function turned(nat: Size, rotation: number): Size {
  return rotation % 180 === 0 ? nat : { w: nat.h, h: nat.w };
}

/** What to multiply the picture's own pixels by to just fit the box: smaller ones are not blown up past their own size. */
export function fitScale(nat: Size, rotation: number, box: Size): number {
  const t = turned(nat, rotation);
  if (t.w <= 0 || t.h <= 0 || box.w <= 0 || box.h <= 0) return 1;
  return Math.min(1, box.w / t.w, box.h / t.h);
}

/** Zoom by `factor` keeping the point (px, py) under the finger or pointer where it is. */
export function zoomAt(v: View, factor: number, px: number, py: number): View {
  const scale = clamp(v.scale * factor, MIN_SCALE, MAX_SCALE);
  const k = scale / v.scale;
  return { scale, x: px - (px - v.x) * k, y: py - (py - v.y) * k };
}

/** Keep the picture covering the screen when it is bigger than it, and in the middle when it is not. */
export function limit(v: View, shown: Size, box: Size): View {
  const room = (picture: number, window: number): number => Math.max(0, (picture * v.scale - window) / 2);
  const mx = room(shown.w, box.w);
  const my = room(shown.h, box.h);
  return { scale: v.scale, x: clamp(v.x, -mx, mx) + 0, y: clamp(v.y, -my, my) + 0 }; // + 0: never a negative zero
}

/** Double-tap: in to a comfortable size at the point, or back out if it is already zoomed. */
export function toggleZoom(v: View, px: number, py: number): View {
  return v.scale > 1.05 ? FRESH : zoomAt(v, 2.5, px, py);
}
