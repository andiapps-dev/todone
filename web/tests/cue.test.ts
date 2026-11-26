// @vitest-environment jsdom
// Asked for: tell apart, by buzz or sound, a sentence that went straight in from one that went to "Needs review".
import { afterEach, describe, expect, it, vi } from 'vitest';
import { BUZZ, cue, forgetSound, MARKS, readySound, setVoiceSound, signalOf, TONES, voiceSound } from '../src/lib/cue';
import type { SayOutcome } from '../src/lib/say';

const done = (review: boolean) => ({ kind: 'done', id: 'x', result: { review } }) as unknown as SayOutcome;

function fakeSound() {
  const played: number[] = [];
  let made = 0;
  class Fake {
    currentTime = 0;
    destination = {};
    constructor() {
      made++;
    }
    resume = () => Promise.resolve();
    createOscillator() {
      const osc = { frequency: { value: 0 }, connect() {}, start: () => played.push(osc.frequency.value), stop() {} };
      return osc;
    }
    createGain = () => ({ gain: { value: 0 }, connect() {} });
  }
  vi.stubGlobal('AudioContext', Fake);
  return { played, made: () => made };
}

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
  forgetSound();
});

describe('the four endings', () => {
  it('are told apart by outcome', () => {
    expect(signalOf(done(false))).toBe('added');
    expect(signalOf(done(true))).toBe('review');
    expect(signalOf({ kind: 'queued', message: '' })).toBe('saved');
    expect(signalOf({ kind: 'refused', message: '' })).toBe('failed');
  });

  it('look, sound and feel different from each other', () => {
    for (const set of [MARKS, TONES, BUZZ]) expect(new Set(Object.values(set).map((v) => JSON.stringify(v))).size).toBe(4);
  });
});

describe('playing one', () => {
  it('sounds its own notes and buzzes its own pattern', () => {
    const sound = fakeSound();
    const vibrate = vi.fn();
    vi.stubGlobal('navigator', { vibrate });
    readySound();
    cue('review');
    expect(sound.played).toEqual([550, 550]);
    expect(vibrate).toHaveBeenCalledWith(BUZZ.review);
  });

  it('makes no sound when switched off, but still buzzes', () => {
    const sound = fakeSound();
    const vibrate = vi.fn();
    vi.stubGlobal('navigator', { vibrate });
    expect(voiceSound()).toBe(true);
    setVoiceSound(false);
    readySound();
    cue('added');
    expect(sound.made()).toBe(0);
    expect(vibrate).toHaveBeenCalled();
    setVoiceSound(true);
    expect(voiceSound()).toBe(true);
  });

  it('is quietly nothing where the browser has neither', () => {
    vi.stubGlobal('navigator', {});
    vi.stubGlobal('AudioContext', undefined);
    expect(() => {
      readySound();
      cue('failed');
    }).not.toThrow();
  });
});
