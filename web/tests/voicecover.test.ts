// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { hideVoiceCover, showVoiceCover } from '../src/lib/voicecover';

afterEach(() => {
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
});

describe('the "Listening…" cover shown around a Safari reload', () => {
  it('paints one cover and does not stack a second', () => {
    showVoiceCover();
    showVoiceCover();
    const covers = document.querySelectorAll('#voice-cover');
    expect(covers).toHaveLength(1);
    expect(covers[0].textContent).toBe('Listening…');
    expect(covers[0].getAttribute('role')).toBe('status');
  });
  it('removes it only after two frames, so the panel underneath is painted first', () => {
    const frames: (() => void)[] = [];
    vi.stubGlobal('requestAnimationFrame', (f: () => void) => void frames.push(f));
    showVoiceCover();
    hideVoiceCover();
    expect(document.getElementById('voice-cover')).not.toBeNull();
    frames.shift()!(); // frame 1 schedules frame 2
    expect(document.getElementById('voice-cover')).not.toBeNull();
    frames.shift()!();
    expect(document.getElementById('voice-cover')).toBeNull();
  });
  it('hiding when there is no cover is harmless', () => {
    vi.stubGlobal('requestAnimationFrame', (f: () => void) => f());
    expect(() => hideVoiceCover()).not.toThrow();
  });
});
