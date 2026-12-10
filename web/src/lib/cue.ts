// How a spoken sentence ended, told apart without reading: a mark, a short sound and (where the browser can) a buzz.
// The same four as the phone and watch apps (android/shared/.../Signal.kt):
//
//   added   it is in the list            one short, rising
//   review  look in the Inbox, under To review       two, the same
//   saved   kept, to be sent later       one long, low
//   failed  not added                    three quick, falling
//
// iPhones give web apps no vibration, which is why there is a sound too. It can be switched off for this device.

import type { SayOutcome } from './say';

export type Signal = 'added' | 'review' | 'saved' | 'failed';

export const MARKS: Record<Signal, string> = { added: '✓', review: '⚠', saved: '⏳', failed: '✕' };

/** Notes as [frequency in Hz, start in seconds, length in seconds]. */
export const TONES: Record<Signal, [number, number, number][]> = {
  added: [[660, 0, 0.09], [990, 0.1, 0.12]],
  review: [[550, 0, 0.18], [550, 0.3, 0.18]],
  saved: [[330, 0, 0.45]],
  failed: [[440, 0, 0.08], [330, 0.14, 0.08], [220, 0.28, 0.12]],
};

export const BUZZ: Record<Signal, number[]> = { added: [90], review: [350, 180, 350], saved: [650], failed: [80, 100, 80, 100, 80] };

export function signalOf(o: SayOutcome): Signal {
  if (o.kind === 'queued') return 'saved';
  if (o.kind === 'refused') return 'failed';
  return o.result.review ? 'review' : 'added';
}

const KEY = 'todone.voiceSound';

/** On unless this device switched it off. */
export function voiceSound(): boolean {
  try {
    return localStorage.getItem(KEY) !== 'off';
  } catch {
    return true;
  }
}

export function setVoiceSound(on: boolean): void {
  try {
    if (on) localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, 'off');
  } catch {
    /* not remembered: the default (on) applies next time */
  }
}

type AudioCtor = new () => AudioContext;
let audio: AudioContext | null = null;

/**
 * Browsers only let sound start from a tap, and the answer comes later: call this during the tap (the microphone, or
 * Add) so the sound can be played when it arrives.
 */
export function readySound(): void {
  if (!voiceSound()) return;
  try {
    const Ctor = (globalThis.AudioContext ?? (globalThis as { webkitAudioContext?: AudioCtor }).webkitAudioContext) as AudioCtor | undefined;
    if (!Ctor) return;
    audio ??= new Ctor();
    void audio.resume?.();
  } catch {
    audio = null;
  }
}

/** Buzz and sound for how it ended. Where neither is possible the screen still says. */
export function cue(signal: Signal): void {
  try {
    navigator.vibrate?.(BUZZ[signal]);
  } catch {
    /* not allowed here */
  }
  if (!voiceSound() || !audio) return;
  try {
    const now = audio.currentTime;
    for (const [hz, at, length] of TONES[signal]) {
      const osc = audio.createOscillator();
      const gain = audio.createGain();
      osc.frequency.value = hz;
      gain.gain.value = 0.15;
      osc.connect(gain);
      gain.connect(audio.destination);
      osc.start(now + at);
      osc.stop(now + at + length);
    }
  } catch {
    /* the sound system is not available just now */
  }
}

/** For tests: forget the sound system made by an earlier one. */
export function forgetSound(): void {
  audio = null;
}
