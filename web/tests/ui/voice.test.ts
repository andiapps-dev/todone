// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { NO_SIGN_OF_LIFE_MS, NO_SPEECH_EVER_MS } from '../../src/lib/say';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;

/** A speech recognizer the test drives by hand, like the browser would. */
class FakeRec {
  static all: FakeRec[] = [];
  static throwOnStart = false;
  lang = '';
  interimResults = false;
  continuous = true;
  maxAlternatives = 0;
  started = 0;
  stopped = 0;
  onresult: ((e: unknown) => void) | null = null;
  onerror: ((e: { error: string }) => void) | null = null;
  onend: (() => void) | null = null;
  onaudiostart: (() => void) | null = null;
  onspeechstart: (() => void) | null = null;
  constructor() {
    FakeRec.all.push(this);
  }
  start() {
    if (FakeRec.throwOnStart) throw new Error('already started');
    this.started++;
  }
  stop() {
    this.stopped++;
    this.onend?.();
  }
  say(words: string, final = true) {
    this.onresult?.({ results: [Object.assign([{ transcript: words }], { isFinal: final })] });
  }
}
const rec = () => FakeRec.all.at(-1)!;

const SAFARI = 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1';
const setUA = (ua: string) => Object.defineProperty(navigator, 'userAgent', { value: ua, configurable: true });

const realLocation = Object.getOwnPropertyDescriptor(window, 'location');

beforeEach(async () => {
  FakeRec.all = [];
  FakeRec.throwOnStart = false;
  vi.resetModules(); // the recognizer and Safari state live in module variables
  (window as unknown as Record<string, unknown>).SpeechRecognition = FakeRec;
});
afterEach(() => {
  ui?.close();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  delete (window as unknown as Record<string, unknown>).SpeechRecognition;
  setUA('Mozilla/5.0 (jsdom)');
  // A test that stubs window.location (to watch for a reload) must not leave the stub for whichever test runs next.
  if (realLocation) Object.defineProperty(window, 'location', realLocation);
  history.replaceState(null, '', '/');
});

const say = (id = 's1', over: Record<string, unknown> = {}) => ({
  json: { message: 'Added milk to Groceries.', listId: 'l1', listName: 'Groceries', tasks: [{ id: 't', title: 'milk' }], review: false, duplicate: false, ...over },
  status: 201,
  id,
});
const posted = () => ui.server.calls.filter((c) => c.path === '/api/capture/say' && c.method === 'POST');
const panel = () => ui.$('.sheet .say');

describe('adding by voice', () => {
  it('the microphone button opens the panel already listening', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    expect(panel()).not.toBeNull();
    expect(rec().started).toBe(1);
    expect(rec().interimResults).toBe(true);
    expect(rec().continuous).toBe(false);
    expect(ui.$('.say-status')!.textContent).toBe('Listening…');
    expect(ui.$('.mic-big')!.getAttribute('aria-pressed')).toBe('true');
  });

  it('shows the words as they come, then adds what was said when listening ends', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => say());
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().onaudiostart?.();
    rec().onspeechstart?.();
    rec().say('add milk', false);
    await ui.settle();
    expect(ui.$<HTMLInputElement>('input[aria-label="What to add"]')!.value).toBe('add milk');
    rec().say('add milk to groceries');
    rec().onend?.();
    await ui.settle(8);
    expect(posted()).toHaveLength(1);
    expect(posted()[0].body).toMatchObject({ text: 'add milk to groceries' });
    expect(ui.$('.say-result')!.textContent).toContain('Added milk to Groceries.');
    expect(ui.$('input[aria-label="What to add"]')!.getAttribute('value') ?? (ui.$('input[aria-label="What to add"]') as HTMLInputElement).value).toBe('');
  });

  it('tapping the microphone again stops and sends what has been heard so far', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => say());
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().say('add eggs', false);
    await ui.click(ui.$('.mic-big'));
    await ui.settle(8);
    expect(rec().stopped).toBe(1);
    expect(posted()[0].body).toMatchObject({ text: 'add eggs' });
  });

  it('offers Open (going to the list) and Undo (taking it back)', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => say());
    ui.server.on('/api/capture/say/', () => ({ json: { removed: 2 } }));
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().say('add milk and eggs');
    rec().onend?.();
    await ui.settle(8);
    await ui.clickText('.say-actions .btn', 'Undo');
    await ui.settle(4);
    expect(ui.server.calls.some((c) => c.path.endsWith('/undo'))).toBe(true);
    expect(ui.$('.say-result')!.textContent).toBe('Taken back: 2 tasks removed.');
    expect(ui.$('.say-actions')).toBeNull(); // nothing left to undo or open
  });

  it('Open closes the panel and goes to the list', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => say('s1', { listId: '22222222-2222-4222-8222-222222222222' }));
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().say('add milk');
    rec().onend?.();
    await ui.settle(8);
    await ui.clickText('.say-actions .btn', 'Open');
    expect(location.hash).toBe('#/l/22222222-2222-4222-8222-222222222222');
    expect(panel()).toBeNull();
  });

  it('says when the undo could not be done', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => say());
    ui.server.on('/api/capture/say/', () => ({ status: 404, json: { error: 'not found' } }));
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().say('add milk');
    rec().onend?.();
    await ui.settle(8);
    await ui.clickText('.say-actions .btn', 'Undo');
    await ui.settle(4);
    expect(ui.$('[role="alert"]')!.textContent).toContain('Could not undo');
  });

  it('a retry that added nothing the second time offers no Undo', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => say('s1', { duplicate: true, message: 'Already added.' }));
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().say('add milk');
    rec().onend?.();
    await ui.settle(8);
    expect(ui.$('.say-result')!.textContent).toContain('Already added.');
    expect(ui.$('.say-actions')).toBeNull();
  });

  it('something the server was unsure about is marked for review', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => say('s1', { review: true, message: 'I was not sure about that.' }));
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().say('add something odd');
    rec().onend?.();
    await ui.settle(8);
    expect(ui.$('.say-result.review')).not.toBeNull();
  });

  it('typing works too, and an empty box adds nothing', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => say());
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    expect(ui.find('.say-form button', 'Add')!.hasAttribute('disabled')).toBe(true);
    await ui.type(ui.$('input[aria-label="What to add"]'), 'add milk to groceries');
    ui.$<HTMLInputElement>('input[aria-label="What to add"]')!.form!.requestSubmit();
    await ui.settle(8);
    expect(posted()[0].body).toMatchObject({ text: 'add milk to groceries' });
  });

  it('keeps the sentence when it cannot be sent now, and says it is waiting', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => ({ status: 503, json: { error: 'down' } }));
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    await ui.type(ui.$('input[aria-label="What to add"]'), 'add milk');
    ui.$<HTMLInputElement>('input[aria-label="What to add"]')!.form!.requestSubmit();
    await ui.settle(8);
    expect(ui.$('.say-result.queued')).not.toBeNull();
    expect(ui.text()).toContain('1 waiting to send');
  });

  it('shows a refusal in the server\'s words', async () => {
    ui = await boot();
    ui.server.on('/api/capture/say', () => ({ status: 400, json: { error: 'a list name is up to 200 characters' } }));
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    await ui.type(ui.$('input[aria-label="What to add"]'), 'add milk');
    ui.$<HTMLInputElement>('input[aria-label="What to add"]')!.form!.requestSubmit();
    await ui.settle(8);
    expect(ui.$('.say-result.refused')!.textContent).toContain('200 characters');
  });
});

describe('when listening goes wrong', () => {
  it('explains a blocked microphone', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().onerror?.({ error: 'not-allowed' });
    rec().onend?.();
    await ui.settle(8);
    expect(ui.$('[role="alert"]')!.textContent!.length).toBeGreaterThan(20);
    expect(posted()).toHaveLength(0);
  });

  it('explains hearing nothing, and says what else happened in plain words', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().onerror?.({ error: 'no-speech' });
    rec().onend?.();
    await ui.settle(4);
    expect(ui.$('[role="alert"]')!.textContent).toContain("didn't hear anything");
    expect(ui.$('details summary')!.textContent).toContain('What the browser reported');
  });

  it('says so when the recognizer ends with nothing heard', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().onend?.();
    await ui.settle(4);
    expect(ui.$('[role="alert"]')!.textContent).toContain("didn't hear anything");
  });

  it('says so when listening cannot start at all, and lets the person tap to retry', async () => {
    FakeRec.throwOnStart = true;
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    expect(ui.$('[role="alert"]')!.textContent).toContain('Could not start listening');
    FakeRec.throwOnStart = false;
    await ui.click(ui.$('.mic-big'));
    expect(ui.$('.say-status')!.textContent).toBe('Listening…');
  });

  // The browser suite shortens these two (e2e/voice.go, which looks for exactly these values), so they are pinned here.
  it('waits 8 seconds for any sign of life and 20 for speech', () => {
    expect([NO_SIGN_OF_LIFE_MS, NO_SPEECH_EVER_MS]).toEqual([8_000, 20_000]);
  });

  it('gives up on a microphone that never responds, so a tap tries a fresh one', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    rec().onend?.(); // the first attempt ends with nothing, so listening can start again
    await ui.settle(4);
    vi.useFakeTimers(); // from here the watchdog is on the fake clock
    ui.$<HTMLElement>('.mic-big')!.click();
    await vi.advanceTimersByTimeAsync(NO_SIGN_OF_LIFE_MS + 50);
    ui.flush();
    expect(ui.$('[role="alert"]')!.textContent).toContain('did not respond');
    expect(ui.$('.say-status')!.textContent).toBe('Tap and speak');
    const stuck = rec();
    vi.useRealTimers();
    await ui.click(ui.$('.mic-big'));
    expect(rec()).not.toBe(stuck); // the stuck one was thrown away
    expect(rec().started).toBe(1);
  });

  it('gives up on a microphone that starts but never hears anything', async () => {
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    vi.useFakeTimers();
    rec().onaudiostart?.();
    await vi.advanceTimersByTimeAsync(NO_SIGN_OF_LIFE_MS + 50);
    ui.flush();
    expect(ui.$('[role="alert"]')).toBeNull(); // audio started, so the longer wait applies
    await vi.advanceTimersByTimeAsync(NO_SPEECH_EVER_MS);
    ui.flush();
    expect(ui.$('[role="alert"]')!.textContent).toContain('did not respond');
  });
});

describe('without a speech recognizer', () => {
  it('says to type or dictate, and typing still works', async () => {
    delete (window as unknown as Record<string, unknown>).SpeechRecognition;
    ui = await boot();
    ui.server.on('/api/capture/say', () => say());
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    expect(ui.$('.mic-big')).toBeNull();
    expect(ui.$('.say-status')!.textContent).toContain('cannot listen');
    await ui.type(ui.$('input[aria-label="What to add"]'), 'add milk');
    ui.$<HTMLInputElement>('input[aria-label="What to add"]')!.form!.requestSubmit();
    await ui.settle(8);
    expect(posted()).toHaveLength(1);
  });
});

describe('opened from the launcher or after a reload', () => {
  it('?voice=1 opens the panel listening, and the address is cleaned so a reload does not listen again', async () => {
    ui = await boot({ before: () => history.replaceState(null, '', '/?voice=1') });
    expect(panel()).not.toBeNull();
    expect(rec().started).toBe(1);
    expect(location.search).toBe('');
  });

  it('closing the launcher panel stops listening', async () => {
    ui = await boot({ before: () => history.replaceState(null, '', '/?voice=1') });
    const r = rec();
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(panel()).toBeNull();
    expect(r.stopped).toBeGreaterThan(0);
    expect(r.onresult).toBeNull(); // and its late events can no longer touch anything
  });

  it('on Safari a second use reloads the page to revive the microphone, and the panel comes back by itself', async () => {
    setUA(SAFARI);
    ui = await boot();
    await ui.click(ui.$('button[aria-label="Add by voice"]'));
    expect(panel()!.querySelector('p.dim.small')!.textContent).toContain('iPhone and Safari');
    rec().say('add milk');
    ui.server.on('/api/capture/say', () => say());
    rec().onend?.();
    await ui.settle(8);
    // A second tap would reload; the reload itself is not implemented by jsdom, so look at what it prepared.
    const reload = vi.fn();
    Object.defineProperty(window, 'location', { value: { ...window.location, reload, hash: location.hash, search: '' }, configurable: true });
    await ui.click(ui.$('.mic-big'));
    expect(sessionStorage.getItem('todone.voice.resume')).not.toBeNull();
    expect(reload).toHaveBeenCalled();
    expect(document.getElementById('voice-cover')).not.toBeNull();
  });

  it('a page reloaded for the microphone reopens the panel for the same list, listening', async () => {
    ui = await boot({ before: () => sessionStorage.setItem('todone.voice.resume', 'Groceries') });
    expect(panel()).not.toBeNull();
    expect(rec().started).toBe(1);
    expect(sessionStorage.getItem('todone.voice.resume')).toBeNull(); // used once
  });
});
