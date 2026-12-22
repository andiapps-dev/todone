import { describe, expect, it } from 'vitest';
import { FRESH, MAX_SCALE, fitScale, limit, toggleZoom, turned, zoomAt } from '../src/lib/zoom';

describe('picture zoom arithmetic', () => {
  it('a quarter turn swaps the sides and a half turn does not', () => {
    expect(turned({ w: 400, h: 100 }, 90)).toEqual({ w: 100, h: 400 });
    expect(turned({ w: 400, h: 100 }, 270)).toEqual({ w: 100, h: 400 });
    expect(turned({ w: 400, h: 100 }, 180)).toEqual({ w: 400, h: 100 });
    expect(turned({ w: 400, h: 100 }, 0)).toEqual({ w: 400, h: 100 });
  });

  it('fits a big picture to the screen, and leaves a small one its own size', () => {
    expect(fitScale({ w: 2000, h: 1000 }, 0, { w: 1000, h: 1000 })).toBe(0.5);
    expect(fitScale({ w: 100, h: 50 }, 0, { w: 1000, h: 1000 })).toBe(1);
  });

  it('fits a turned picture by its turned sides', () => {
    // Wide picture on a tall screen: upright it is limited by width, on its side by height.
    expect(fitScale({ w: 2000, h: 1000 }, 0, { w: 1000, h: 2000 })).toBe(0.5);
    expect(fitScale({ w: 2000, h: 1000 }, 90, { w: 1000, h: 2000 })).toBe(1);
  });

  it('does not divide by nothing before the picture or the screen has a size', () => {
    expect(fitScale({ w: 0, h: 0 }, 0, { w: 100, h: 100 })).toBe(1);
    expect(fitScale({ w: 10, h: 10 }, 0, { w: 0, h: 0 })).toBe(1);
  });

  it('zooms about a point so that point stays under the finger', () => {
    const v = zoomAt(FRESH, 2, 100, 40);
    expect(v.scale).toBe(2);
    // The point at (100, 40) before is at (100, 40) after: position = x + scale * original, original = 100 -> x = -100.
    expect(v.x).toBe(-100);
    expect(v.y).toBe(-40);
  });

  it('never zooms out past fitting, nor in past the maximum', () => {
    expect(zoomAt(FRESH, 0.1, 0, 0).scale).toBe(1);
    expect(zoomAt(FRESH, 1000, 0, 0).scale).toBe(MAX_SCALE);
  });

  it('keeps a picture that is smaller than the screen in the middle', () => {
    expect(limit({ scale: 1, x: 50, y: -50 }, { w: 500, h: 500 }, { w: 1000, h: 1000 })).toEqual({ scale: 1, x: 0, y: 0 });
  });

  it('lets a zoomed picture be dragged only until its edge reaches the screen edge', () => {
    // 1000 wide at 2x is 2000 on a 1000 screen: 500 either way. 600 tall at 2x is 1200 on 1000: 100 either way.
    const v = limit({ scale: 2, x: 900, y: -900 }, { w: 1000, h: 600 }, { w: 1000, h: 1000 });
    expect(v).toEqual({ scale: 2, x: 500, y: -100 });
  });

  it('double-tap zooms in at the point, and a second one puts it back', () => {
    const zoomed = toggleZoom(FRESH, 10, 10);
    expect(zoomed.scale).toBe(2.5);
    expect(toggleZoom(zoomed, 10, 10)).toEqual(FRESH);
  });
});
