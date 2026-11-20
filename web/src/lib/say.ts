// Saying (or typing) a sentence to ToDone: "add milk, eggs and bread to groceries on friday at 9am".
// The server works out the items, the list, the date and the reminder; this only gets the words there.
// If there is no connection the sentence is kept on this device and sent later, with the same id each time,
// so a retry after a lost reply never adds it twice.

import { AuthError, HttpError, NetworkError, type Api, type SayResult } from './api';

export interface PendingSay {
  id: string;
  text: string;
  list: string;
}

/** Where waiting sentences are kept (localStorage in the app; a plain object in tests). */
export interface KeyValue {
  getItem(k: string): string | null;
  setItem(k: string, v: string): void;
}

export class SayQueue {
  constructor(
    private readonly store: KeyValue,
    private readonly key: string,
  ) {}

  all(): PendingSay[] {
    try {
      const v = JSON.parse(this.store.getItem(this.key) ?? '[]');
      return Array.isArray(v) ? v.filter((x) => x && typeof x.id === 'string' && typeof x.text === 'string') : [];
    } catch {
      return [];
    }
  }

  private save(items: PendingSay[]): void {
    try {
      this.store.setItem(this.key, JSON.stringify(items));
    } catch {
      /* storage full or blocked: nothing more we can do */
    }
  }

  add(item: PendingSay): void {
    this.save([...this.all(), item]);
  }

  remove(id: string): void {
    this.save(this.all().filter((x) => x.id !== id));
  }

  get size(): number {
    return this.all().length;
  }
}

export type SayOutcome =
  | { kind: 'done'; result: SayResult; id: string } // id: the sentence's, for taking it back
  | { kind: 'queued'; message: string } // kept on this device, will be sent when possible
  | { kind: 'refused'; message: string }; // the server said no, for good

export interface FlushResult {
  sent: number;
  dropped: number;
  remaining: number;
  stuck: 'offline' | 'auth' | null;
}

const zone = (): string => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
  } catch {
    return '';
  }
};

const newId = (): string => crypto.randomUUID();

type Sender = Pick<Api, 'say'>;

/** Send what is waiting, oldest first, stopping at the first thing that cannot be sent right now. */
export async function flushSays(api: Sender, queue: SayQueue): Promise<FlushResult> {
  let sent = 0;
  let dropped = 0;
  let stuck: FlushResult['stuck'] = null;
  for (const item of queue.all()) {
    try {
      await api.say({ text: item.text, id: item.id, defaultList: item.list, tz: zone() });
      queue.remove(item.id);
      sent++;
    } catch (e) {
      if (e instanceof HttpError) {
        queue.remove(item.id); // refused for good: do not keep it forever
        dropped++;
      } else {
        stuck = e instanceof AuthError ? 'auth' : 'offline';
        break;
      }
    }
  }
  return { sent, dropped, remaining: queue.size, stuck };
}

/** Say a sentence: send it now, or keep it for later if it cannot be sent. */
export async function say(api: Sender, queue: SayQueue, text: string, list: string, id: string = newId()): Promise<SayOutcome> {
  const clean = text.trim().replace(/\s+/g, ' ');
  if (!clean) return { kind: 'refused', message: 'There was nothing to add.' };

  const flushed = await flushSays(api, queue); // older sentences first
  const item: PendingSay = { id, text: clean, list };
  const keep = (why: 'offline' | 'auth'): SayOutcome => {
    queue.add(item);
    return {
      kind: 'queued',
      message: why === 'auth' ? 'You are signed out: saved here, and it will be added after you sign in.' : "No connection: saved here, to be added when you're online.",
    };
  };
  if (flushed.stuck) return keep(flushed.stuck);
  try {
    return { kind: 'done', id, result: await api.say({ text: clean, id, defaultList: list, tz: zone() }) };
  } catch (e) {
    if (e instanceof HttpError) return { kind: 'refused', message: `ToDone refused that: ${e.message}` };
    return keep(e instanceof AuthError ? 'auth' : 'offline');
  }
}

// ---- the browser's speech recognition ----

/** The constructor for the browser's speech recognition, or null where there is none (Firefox, and iPhone Home Screen apps). */
export function speechRecognizer(win: unknown = typeof window === 'undefined' ? undefined : window): (new () => SpeechRecognitionLike) | null {
  const w = win as Record<string, unknown> | undefined;
  const ctor = (w?.SpeechRecognition ?? w?.webkitSpeechRecognition) as (new () => SpeechRecognitionLike) | undefined;
  return ctor ?? null;
}

let shared: SpeechRecognitionLike | null = null;

/**
 * One recognizer for the whole page, made on first use. Safari gets stuck ("listening" with nothing coming
 * through) when a new one is made after an earlier one was closed, so it is reused; every listen sets its own
 * handlers. [dropRecognizer] throws it away after it stops responding, so the next listen starts fresh.
 */
export function sharedRecognizer(Ctor: new () => SpeechRecognitionLike): SpeechRecognitionLike {
  return (shared ??= new Ctor());
}
export function dropRecognizer(): void {
  shared = null;
}

/** Safari, and every browser on an iPhone or iPad (they all use Safari's engine and its speech recognizer). */
export function isSafariEngine(ua: string = typeof navigator === 'undefined' ? '' : navigator.userAgent): boolean {
  if (/iPhone|iPad|iPod/.test(ua)) return true;
  return /Safari\//.test(ua) && !/Chrome|Chromium|CriOS|Android|Edg|OPR/.test(ua);
}

const RESUME_KEY = 'todone.voice.resume';
let recognizedOnce = false;
/** Safari's recognizer goes silent after its first successful use in a page; a reload revives it. */
export const markRecognized = (): void => {
  recognizedOnce = true;
};
export const recognizedBefore = (): boolean => recognizedOnce;

/** Remember to reopen the voice panel (for this list) after the page reloads. */
export function resumeVoiceAfterReload(list: string): void {
  try {
    sessionStorage.setItem(RESUME_KEY, list);
  } catch {
    /* private mode: the person just taps the microphone again */
  }
}

/** The list to reopen the voice panel for, once, if a reload was made to revive the microphone. */
export function takeVoiceResume(): string | null {
  try {
    const v = sessionStorage.getItem(RESUME_KEY);
    sessionStorage.removeItem(RESUME_KEY);
    return v;
  } catch {
    return null;
  }
}

/** After the microphone has started but said nothing at all (no speech, no result, no end) for this long, give up. */
export const NO_SPEECH_EVER_MS = 20000;

/** How long to wait for the microphone to show any sign of life before giving up on this attempt. */
export const NO_SIGN_OF_LIFE_MS = 8000;

/** The small part of the browser's SpeechRecognition that is used. */
export interface SpeechRecognitionLike {
  lang: string;
  interimResults: boolean;
  continuous: boolean;
  maxAlternatives: number;
  onresult: ((e: SpeechResultEventLike) => void) | null;
  onerror: ((e: { error: string }) => void) | null;
  onend: (() => void) | null;
  onaudiostart?: (() => void) | null;
  onspeechstart?: (() => void) | null;
  start(): void;
  stop(): void;
  abort(): void;
}

export interface SpeechResultEventLike {
  resultIndex: number;
  results: ArrayLike<ArrayLike<{ transcript: string }> & { isFinal: boolean }>;
}

/** What has been heard so far, joined, and whether the last piece is final. */
export function heard(e: SpeechResultEventLike): { text: string; final: boolean } {
  let text = '';
  let final = true;
  for (let i = 0; i < e.results.length; i++) {
    const r = e.results[i];
    text += (text ? ' ' : '') + (r[0]?.transcript ?? '').trim();
    if (!r.isFinal) final = false;
  }
  return { text: text.trim(), final };
}

export function describeSpeechError(code: string): string {
  switch (code) {
    case 'not-allowed':
      return 'The microphone is blocked. Allow it for this site in the browser, then try again.';
    case 'service-not-allowed':
      return "This browser won't let the page use its speech recognition (a privacy setting, a policy, or a browser without Google's speech service). You can type instead.";
    case 'no-speech':
      return "I didn't hear anything. Tap the microphone and try again.";
    case 'audio-capture':
      return 'No microphone was found.';
    case 'network':
      return 'Speech recognition needs an internet connection. You can type instead.';
    case 'language-not-supported':
      return "This browser can't recognize that language. You can type instead.";
    case 'aborted':
      return '';
    default:
      return 'Speech recognition did not work. You can type instead.';
  }
}

export type MicPermission = 'granted' | 'denied' | 'prompt' | 'unknown';

/** What the browser says about the microphone permission for this site ('unknown' where it will not say). */
export async function micPermission(): Promise<MicPermission> {
  try {
    const p = await navigator.permissions.query({ name: 'microphone' as PermissionName });
    return p.state === 'granted' || p.state === 'denied' || p.state === 'prompt' ? p.state : 'unknown';
  } catch {
    return 'unknown';
  }
}

/**
 * "not-allowed" from the recognizer means several different things. Say the right one: blocked, not asked yet,
 * the browser did not let it start by itself (when it was started automatically), or refused although the
 * microphone is allowed (a browser setting or policy).
 */
export function explainNotAllowed(state: MicPermission, startedAutomatically: boolean): string {
  if (state === 'denied') return describeSpeechError('not-allowed');
  if (state === 'prompt') return 'Allow the microphone when the browser asks, then tap the microphone again.';
  if (state === 'granted') {
    return startedAutomatically
      ? 'Tap the microphone to start listening.'
      : 'The browser would not start listening, even though the microphone is allowed for this site (a browser setting or policy). You can type instead.';
  }
  return describeSpeechError('not-allowed');
}
