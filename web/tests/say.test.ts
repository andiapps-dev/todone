import { describe, expect, it } from 'vitest';
import { AuthError, HttpError, NetworkError, type SayResult } from '../src/lib/api';
import { describeSpeechError, explainNotAllowed, flushSays, heard, SayQueue, say, speechRecognizer } from '../src/lib/say';

class MemoryStore {
  v = new Map<string, string>();
  getItem(k: string) {
    return this.v.get(k) ?? null;
  }
  setItem(k: string, x: string) {
    this.v.set(k, x);
  }
}

const result = (text: string): SayResult => ({ message: `Added: ${text}`, listId: 'L', listName: 'Inbox', tasks: [], review: false, duplicate: false });

/** A pretend server: answers in order, then succeeds; remembers what it was sent. */
function server(...answers: (Error | 'ok')[]) {
  const sent: { text: string; id?: string; defaultList?: string; tz?: string }[] = [];
  const q = [...answers];
  return {
    sent,
    api: {
      say: async (b: { text: string; id?: string; defaultList?: string; tz?: string }) => {
        const a = q.shift() ?? 'ok';
        if (a !== 'ok') throw a;
        sent.push(b);
        return result(b.text);
      },
    },
  };
}

const queue = () => new SayQueue(new MemoryStore(), 'k');

describe('reviving the microphone by reloading', () => {
  it('remembers the list across a reload, once', async () => {
    const { resumeVoiceAfterReload, takeVoiceResume } = await import('../src/lib/say');
    const store = new Map<string, string>();
    (globalThis as unknown as { sessionStorage: unknown }).sessionStorage = {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
      removeItem: (k: string) => void store.delete(k),
    };
    expect(takeVoiceResume()).toBeNull();
    resumeVoiceAfterReload('Groceries');
    expect(takeVoiceResume()).toBe('Groceries');
    expect(takeVoiceResume()).toBeNull(); // used up: a later reload does not reopen it
  });
});

describe('telling Safari from Chrome', () => {
  it('treats Safari and every iPhone browser as Safari, and Chrome as not', async () => {
    const { isSafariEngine } = await import('../src/lib/say');
    expect(isSafariEngine('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15')).toBe(true);
    expect(isSafariEngine('Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/126.0 Mobile/15E148 Safari/604.1')).toBe(true);
    expect(isSafariEngine('Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36')).toBe(false);
    expect(isSafariEngine('Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Mobile Safari/537.36')).toBe(false);
  });
});

describe('the shared recognizer', () => {
  it('is made once and reused until it is dropped', async () => {
    const { sharedRecognizer, dropRecognizer } = await import('../src/lib/say');
    let made = 0;
    class R {
      constructor() { made++; }
    }
    const Ctor = R as unknown as new () => import('../src/lib/say').SpeechRecognitionLike;
    dropRecognizer();
    const a = sharedRecognizer(Ctor);
    expect(sharedRecognizer(Ctor)).toBe(a);
    expect(made).toBe(1);
    dropRecognizer();
    expect(sharedRecognizer(Ctor)).not.toBe(a);
    expect(made).toBe(2);
    dropRecognizer();
  });
});

describe('saying a sentence', () => {
  it('sends it as said, with a zone and an id, and shows the server answer', async () => {
    const s = server();
    const o = await say(s.api, queue(), '  add milk,  eggs and bread to groceries ', 'Inbox', 'id-1');
    expect(o).toMatchObject({ kind: 'done', result: { message: 'Added: add milk, eggs and bread to groceries' } });
    expect(s.sent).toHaveLength(1);
    expect(s.sent[0]).toMatchObject({ text: 'add milk, eggs and bread to groceries', id: 'id-1', defaultList: 'Inbox' });
    expect(typeof s.sent[0].tz).toBe('string');
  });

  it('keeps it when there is no connection, and sends it later with the same id', async () => {
    const q = queue();
    const s = server(new NetworkError('offline'));
    const o = await say(s.api, q, 'add milk to groceries', 'Inbox', 'id-2');
    expect(o).toMatchObject({ kind: 'queued' });
    expect(q.all().map((x) => x.id)).toEqual(['id-2']);
    const f = await flushSays(s.api, q);
    expect(f).toMatchObject({ sent: 1, remaining: 0, stuck: null });
    expect(s.sent[0].id).toBe('id-2');
  });

  it('keeps it when signed out, and says so', async () => {
    const q = queue();
    const o = await say(server(new AuthError()).api, q, 'milk', 'Inbox');
    expect(o).toMatchObject({ kind: 'queued' });
    expect((o as { message: string }).message).toContain('signed out');
    expect(q.size).toBe(1);
  });

  it('does not keep what the server refuses for good', async () => {
    const q = queue();
    const o = await say(server(new HttpError(400, 'there was nothing to add')).api, q, 'add', 'Inbox');
    expect(o).toMatchObject({ kind: 'refused' });
    expect(q.size).toBe(0);
  });

  it('sends waiting sentences before new ones and never jumps the queue', async () => {
    const q = queue();
    await say(server(new NetworkError('x')).api, q, 'first', 'Inbox', 'a');
    // still offline when the second is said: it waits behind the first
    const s = server(new NetworkError('x'));
    const o = await say(s.api, q, 'second', 'Inbox', 'b');
    expect(o.kind).toBe('queued');
    expect(q.all().map((x) => x.text)).toEqual(['first', 'second']);
    expect(s.sent).toEqual([]);
    // online again: both go, in order
    const s2 = server();
    const f = await flushSays(s2.api, q);
    expect(f.sent).toBe(2);
    expect(s2.sent.map((x) => x.text)).toEqual(['first', 'second']);
  });

  it('drops a refused waiting sentence and carries on', async () => {
    const q = queue();
    q.add({ id: 'a', text: 'bad', list: 'Inbox' });
    q.add({ id: 'b', text: 'good', list: 'Inbox' });
    const s = server(new HttpError(400, 'no'));
    const f = await flushSays(s.api, q);
    expect(f).toMatchObject({ sent: 1, dropped: 1, remaining: 0 });
  });

  it('says nothing was added for an empty sentence, without calling the server', async () => {
    const s = server();
    expect(await say(s.api, queue(), '   ', 'Inbox')).toMatchObject({ kind: 'refused' });
    expect(s.sent).toEqual([]);
  });

  it('survives garbage in storage', () => {
    const st = new MemoryStore();
    st.setItem('k', '{not json');
    expect(new SayQueue(st, 'k').all()).toEqual([]);
    st.setItem('k', JSON.stringify([{ id: 1 }, { id: 'ok', text: 't', list: 'L' }]));
    expect(new SayQueue(st, 'k').all().map((x) => x.id)).toEqual(['ok']);
  });
});

describe('the browser speech recognizer', () => {
  it('is found under either name, or reported missing', () => {
    class A {}
    expect(speechRecognizer({ SpeechRecognition: A })).toBe(A);
    expect(speechRecognizer({ webkitSpeechRecognition: A })).toBe(A);
    expect(speechRecognizer({})).toBeNull();
    expect(speechRecognizer(undefined)).toBeNull();
  });

  it('joins what was heard and knows when it is final', () => {
    const r = (t: string, isFinal: boolean) => Object.assign([{ transcript: t }], { isFinal });
    expect(heard({ resultIndex: 0, results: [r('add milk', true), r('eggs', false)] })).toEqual({ text: 'add milk eggs', final: false });
    expect(heard({ resultIndex: 0, results: [r('add milk eggs', true)] })).toEqual({ text: 'add milk eggs', final: true });
  });

  it('explains problems in plain words, and stays quiet when we stopped it ourselves', () => {
    expect(describeSpeechError('not-allowed')).toContain('microphone is blocked');
    expect(describeSpeechError('service-not-allowed')).toContain('speech recognition'); // a different problem from a blocked microphone
    expect(describeSpeechError('no-speech')).toContain("didn't hear");
    expect(describeSpeechError('network')).toContain('internet');
    expect(describeSpeechError('aborted')).toBe('');
    expect(describeSpeechError('something-new')).toContain('type instead');
  });
});

describe('why the microphone was refused', () => {
  it('says what is actually wrong', () => {
    expect(explainNotAllowed('denied', false)).toContain('microphone is blocked');
    expect(explainNotAllowed('prompt', false)).toContain('Allow the microphone');
    // allowed, but a launch that started listening by itself was not let to: just ask for a tap, no scary text
    expect(explainNotAllowed('granted', true)).toBe('Tap the microphone to start listening.');
    // allowed, and the person tapped, and it still would not start: not a permission problem
    expect(explainNotAllowed('granted', false)).toContain('even though the microphone is allowed');
    expect(explainNotAllowed('unknown', false)).toContain('microphone is blocked');
  });
});
