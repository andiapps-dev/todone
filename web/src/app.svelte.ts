// Application state shared by every screen. The engine owns the data; this file
// owns "which screen am I on, who am I, and what should the user be told".

import { clearSharedFiles } from './lib/sharefiles';
import { clockLabel } from './lib/morning';
import { sameReminder } from './lib/reminderpick';
import type { ReminderEntry, Repeat } from './lib/engine';
import { describeDay, describeWhen } from './lib/when';
import { localDay } from './lib/views';
import { primeKeyboard } from './lib/primekeyboard';
import { isWide } from './lib/wide';
import { getWhose, setWhose, type Whose } from './lib/whose';
import { Api, AuthError, NetworkError, type ConflictItem, type Me } from './lib/api';
import { judgeBuild, type Mismatch } from './lib/buildcheck';
import { MISMATCH_RELOADED } from './lib/reloadapp';
import { Engine, localZone } from './lib/engine';
import { disable as disablePush, isStandalone } from './lib/push';
import { isLaunch, placeKey, planRestore, worthRemembering } from './lib/place';
import { parseShare, type SharePayload } from './lib/share';
import { flushSays, SayQueue, takeVoiceResume } from './lib/say';
import { saveSharePref } from './lib/sharepref';
import { alsoDone, describeCompletion } from './lib/completion';
import { squareJpeg } from './lib/avatar';
import { describeAssignedToMe, describeOthersDone, showOthersDone } from './lib/othersdone';
import type { OthersDone } from './lib/engine';
import type { Spoken } from './lib/spoken';

export type Phase = 'loading' | 'signedOut' | 'needsNetwork' | 'ready' | 'error';

export interface Toast {
  id: number;
  text: string;
  undo?: () => void;
  label: string;
}

export type Route =
  | { name: 'lists' }
  /** `zoom` is the task whose subtasks the list is showing, in place of the list's own top level. */
  | { name: 'list'; id: string; task?: string; zoom?: string }
  | { name: 'review' }
  | { name: 'today' }
  | { name: 'upcoming' }
  | { name: 'important' }
  | { name: 'share' }
  | { name: 'connect' }
  | { name: 'reminders'; tab: 'due' | 'upcoming' | 'overdue' }
  /** `section` is the part of the page to show first. */
  | { name: 'settings'; section?: 'device' | 'sharing' }
  | { name: 'stats' }
  | { name: 'help' }
  | { name: 'changelog' }
  | { name: 'activity'; list?: string }
  | { name: 'admin' }
  | { name: 'trash' }
  | { name: 'search'; list?: string };

const SEARCH_ROUTE = /^#\/search(?:\/([0-9a-f-]{36}))?$/;
const ACTIVITY_ROUTE = /^#\/activity(?:\/([0-9a-f-]{36}))?$/;
const LIST_ROUTE = /^#\/l\/([0-9a-f-]{36})(?:\/z\/([0-9a-f-]{36}))?(?:\/t\/([0-9a-f-]{36}))?$/;

/** The address of a list, optionally zoomed into one of its tasks and/or with a task's details open. */
export function listHash(listId: string, o: { zoom?: string | null; task?: string | null } = {}): string {
  return `#/l/${listId}${o.zoom ? `/z/${o.zoom}` : ''}${o.task ? `/t/${o.task}` : ''}`;
}

export function parseRoute(hash: string): Route {
  if (hash === '#/review') return { name: 'review' };
  if (hash === '#/today') return { name: 'today' };
  if (hash === '#/upcoming') return { name: 'upcoming' };
  if (hash === '#/important') return { name: 'important' };
  if (hash === '#/done') return { name: 'today' }; // Done today is a section of Today now
  if (hash === '#/connect') return { name: 'connect' };
  if (hash === '#/reminders') return { name: 'reminders', tab: 'due' };
  if (hash === '#/reminders/upcoming') return { name: 'reminders', tab: 'upcoming' };
  if (hash === '#/reminders/overdue') return { name: 'reminders', tab: 'overdue' };
  if (hash === '#/settings') return { name: 'settings' };
  if (hash === '#/settings/sharing') return { name: 'settings', section: 'sharing' };
  // Where notifications used to be on their own: old bookmarks and open pages still arrive.
  if (hash === '#/notifications') return { name: 'settings', section: 'device' };
  if (hash === '#/stats') return { name: 'stats' };
  if (hash === '#/help') return { name: 'help' };
  if (hash === '#/changelog') return { name: 'changelog' };
  if (hash === '#/admin') return { name: 'admin' };
  if (hash === '#/trash') return { name: 'trash' };
  const am = ACTIVITY_ROUTE.exec(hash);
  if (am) return { name: 'activity', list: am[1] };
  const sm = SEARCH_ROUTE.exec(hash);
  if (sm) return { name: 'search', list: sm[1] };
  const m = LIST_ROUTE.exec(hash);
  return m ? { name: 'list', id: m[1], zoom: m[2], task: m[3] } : { name: 'lists' };
}

const USER_KEY = 'todone.user';

/** Settles with `p`, or fails with `message` if it takes longer than `ms` (a promise that never settles must not leave a screen waiting). */
export function withTimeout<T>(p: Promise<T>, ms: number, message: string): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const t = setTimeout(() => reject(new Error(message)), ms);
    p.then(
      (v) => {
        clearTimeout(t);
        resolve(v);
      },
      (e) => {
        clearTimeout(t);
        reject(e);
      },
    );
  });
}

class App {
  /** The sync engine; raw so Svelte does not wrap the whole data model in proxies. */
  engine: Engine | null = $state.raw(null);
  /** Bumped whenever the engine's data or status changes; components read it to re-render. */
  version = $state(0);
  phase: Phase = $state('loading');
  user: Me | null = $state(null);
  error = $state('');
  toast: Toast | null = $state(null);

  /** Set by the sidebar's "New list": the lists screen puts the cursor in its add box as soon as it is showing. */
  wantNewListFocus = $state(false);

  /** The task whose quick actions are open (press and hold, or right-click, on a row). */
  actionsFor: string | null = $state(null);
  /** The calendar popup asked for from a "Pick date…" button or menu item, and what to do with the day picked. */
  datePick: { title: string; value?: string; at?: DOMRect; onpick: (day: string) => void } | null = $state(null);
  /** The reminder popup: for which task, the reminder being changed (if any), and what it was opened from. */
  picker: { taskId: string; edit?: ReminderEntry; at?: DOMRect } | null = $state(null);
  /** Whom the reminder being made in the picker is for: someone else's user id, or null for this person. Set by the popup. */
  remindFor: string | null = $state(null);
  /** The history popup: of which task, and what it was opened from. */
  historyFor: { taskId: string; at?: DOMRect } | null = $state(null);
  /** The picture being looked at full screen, if any. */
  viewing: { attachmentId: string } | null = $state(null);
  /** Picking several tasks to act on at once; `selected` holds their ids. */
  selecting = $state(false);
  selected: string[] = $state([]);

  /** Which page of the quick actions to open on ('list' = the move-to-another-list picker). */
  actionsView: 'menu' | 'move' | 'category' = $state('menu');
  /** The quick actions were opened from the task's details, so "Open details" has nothing to do there. */
  actionsFromDetails = false;
  /** What the quick actions were opened from, when it is not the task's row (the list menu, inside that task). */
  actionsAt: DOMRect | undefined;
  openActions(taskId: string, view: 'menu' | 'move' | 'category' = 'menu', fromDetails = false, at?: DOMRect): void {
    this.actionsAt = at;
    this.actionsFromDetails = fromDetails;
    this.actionsView = view;
    this.actionsFor = taskId;
    // Having found the quick actions, nobody needs telling how (the tip on the lists says so until then).
    try {
      localStorage.setItem('todone.tip.hold', '1');
    } catch {
      /* the tip is shown again */
    }
  }
  startSelect(taskId?: string): void {
    this.actionsFor = null;
    this.selecting = true;
    this.selected = taskId ? [taskId] : [];
  }
  toggleSelect(taskId: string): void {
    this.selected = this.selected.includes(taskId) ? this.selected.filter((x) => x !== taskId) : [...this.selected, taskId];
  }
  endSelect(): void {
    this.selecting = false;
    this.selected = [];
  }
  /** Edits of mine that someone else's edit replaced, waiting for me to review. */
  conflicts: ConflictItem[] = $state([]);
  /** On a wide screen: the task whose details sit beside a page across lists (Today, Search, ...). */
  peek: string | null = $state(null);
  route: Route = $state(parseRoute(typeof location === 'undefined' ? '' : location.hash));

  /** Wall-clock time, refreshed every 30 s, so "due now" updates while the app is open. */
  nowMs = $state(Date.now());

  /** The saved Everyone / Me choice (see lib/whose.ts), here so counts on screen follow it as it changes. */
  justMe = $state(getWhose() === 'me');
  chooseWhose(v: Whose): void {
    setWhose(v); // a person's id is not remembered
    if (v === 'all' || v === 'me') this.justMe = v === 'me';
  }

  /** A newer version of the app has been downloaded and the page is about to reload into it. */
  updateReady = $state(false);
  /** ...and its reload is being held back, because words are typed in a box and not yet sent. */
  updateHeld = $state(false);

  /** Opened from the "Add by voice" launcher (/?voice=1): show the voice panel, already listening. */
  voiceLaunch = $state(false);
  /** Where a spoken sentence with no destination goes, for a panel reopened after a reload. */
  voiceList = $state('Inbox');

  /** What the phone's share sheet handed us (ToDone opened at /share), until it is saved or dismissed. */
  share: SharePayload | null = $state(null);

  readonly api = new Api({ clientBuild: __BUILD_ID__, onServer: (info) => this.seenServer(info) });

  /** Set when this page is not the build the server is serving: the page then says so and stops sending changes. */
  buildMismatch: Mismatch | null = $state(null);
  /** Reloading did not help (the browser held on to the old files): offer to clear them. */
  stillMismatched = $state(false);

  private seenServer(info: { build: string | null; version: string | null }): void {
    if (this.buildMismatch) return;
    const m = judgeBuild({ build: __BUILD_ID__, version: __APP_VERSION__ }, info);
    if (!m) return;
    this.buildMismatch = m;
    let reloadedFor: string | null = null;
    try {
      reloadedFor = sessionStorage.getItem(MISMATCH_RELOADED);
    } catch {
      /* private mode: no memory of having reloaded */
    }
    this.stillMismatched = reloadedFor === m.server.build;
    this.engine?.pauseSync();
  }
  private toastTimer: ReturnType<typeof setTimeout> | undefined;
  private toastSeq = 0;
  private lastConflictCheck: number | null = null;

  /** How long opening the local database may take before the app says so instead of waiting for ever. */
  openTimeoutMs = 10_000;

  /** Start the app over (a reload). Its own method so a test can watch for it. */
  restart(): void {
    location.reload();
  }

  /**
   * How many times the address has changed since the app started, from anything the person did: a link, a tap, Back.
   * Zero means the page has only just loaded (or just put itself back where it was), so what it first shows was not
   * something they went to. The place restored on launch does not count.
   */
  navigations = 0;
  /** The addresses the launch restore is about to set, so their change events are not counted as the person's. */
  private restored = new Set<string>();

  async init(): Promise<void> {
    window.addEventListener('hashchange', () => {
      if (this.share && !location.hash) return; // still on the share screen
      if (!this.restored.delete(location.hash)) this.navigations++;
      this.route = parseRoute(location.hash);
      // Whatever sheet was open is closed by now (Back, or a link): the next one starts afresh.
      if (this.route.name !== 'list' || !this.route.task) this.sheetDepth = 0;
      this.rememberPlace();
    });
    setInterval(() => this.tick(), 30_000);
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) this.tick();
    });
    window.addEventListener('focus', () => this.tick());
    // The notification's Done/Snooze buttons changed something on the server.
    navigator.serviceWorker?.addEventListener('message', (e: MessageEvent) => {
      if (e.data?.type === 'sync') void this.engine?.sync();
      // A tapped notification whose window the worker could not redirect. Only places inside this app.
      if (e.data?.type === 'open' && typeof e.data.url === 'string' && e.data.url.startsWith('/#/')) location.hash = e.data.url.slice(1);
    });

    let me: Me | null = null;
    try {
      me = await this.api.me();
      localStorage.setItem(USER_KEY, JSON.stringify(me));
    } catch (e) {
      if (e instanceof AuthError) {
        this.phase = 'signedOut';
        return;
      }
      // Offline (or the server is unwell): carry on as the last signed-in user.
      try {
        me = JSON.parse(localStorage.getItem(USER_KEY) ?? 'null') as Me | null;
      } catch {
        me = null;
      }
      if (!me) {
        this.phase = e instanceof NetworkError ? 'needsNetwork' : 'error';
        this.error = (e as Error).message;
        return;
      }
    }
    this.user = me;
    try {
      // One local database per person, so a shared device never mixes accounts.
      const engine = await withTimeout(
        Engine.open({ api: this.api, dbName: `todone-${me.id}`, userId: me.id }),
        this.openTimeoutMs,
        'The local database did not open. Another window of ToDone on this device may be holding it: close the other ToDone windows and reload.',
      );
      // Another window signed out and deleted this device's copy: start over, which shows the sign-in page, or reopens
      // a fresh copy if this person is still signed in.
      engine.onDatabaseRemoved = () => this.restart();
      engine.subscribe(() => {
        this.version++;
        // After each successful sync, see whether anyone's edit replaced mine.
        const { state, lastSync } = engine.status;
        if (state === 'idle' && lastSync !== null && lastSync !== this.lastConflictCheck) {
          this.lastConflictCheck = lastSync;
          void this.loadConflicts();
        }
      });
      engine.attachmentLimits = me.attachments ?? null;
      engine.onOthersDone = (events) => this.announceOthersDone(events);
      engine.onAssignedToMe = (events) => this.announceAssigned(events);
      this.engine = engine;
      if (this.buildMismatch) engine.pauseSync(); // the server answered /api/me before this engine existed
      this.phase = 'ready';
      const resumeList = takeVoiceResume(); // Safari: the page was reloaded to revive the microphone
      if (resumeList !== null) {
        this.voiceList = resumeList;
        this.voiceLaunch = true;
      } else if (new URLSearchParams(location.search).get('voice') === '1') {
        // A launcher (home-screen shortcut or the app icon's menu) that goes straight to talking.
        this.voiceLaunch = true;
        history.replaceState(null, '', location.pathname + location.hash); // a reload must not start listening again
      } else if (location.pathname === '/share') {
        // Opened from the share sheet: show "save to which list" rather than the last place.
        this.share = parseShare(location.search);
        this.route = { name: 'share' };
      } else {
        this.restorePlace();
      }
      engine.start();
      // Ask the browser not to clear this device's copy (unsent changes with it) when it is short of room. Only as an
      // installed app, where browsers grant it without asking the person anything.
      if (isStandalone()) void navigator.storage?.persist?.().catch(() => {});
      this.watchZone();
      // Keep this device's copy of "where shared things go" current, so a share still works with no connection.
      this.api.shareSettings().then((p) => saveSharePref(me.id, p)).catch(() => {});
      void this.sendWaitingSentences();
      window.addEventListener('online', () => void this.sendWaitingSentences());
      document.addEventListener('visibilitychange', () => {
        if (!document.hidden) void this.sendWaitingSentences();
      });
    } catch (e) {
      this.phase = 'error';
      this.error = (e as Error).message.startsWith('The local database did not open') ? (e as Error).message : `Could not open the local database: ${(e as Error).message}`;
    }
  }

  /**
   * Tell the server which time zone this device is in, now and whenever the app
   * comes back to the foreground, so reminders that follow the person (and quiet
   * hours) move with them. It is cheap and a no-op when nothing changed.
   */
  private lastZone = '';
  private watchZone(): void {
    const report = () => {
      const tz = localZone();
      if (!tz || tz === this.lastZone || (typeof navigator !== 'undefined' && navigator.onLine === false)) return;
      this.api
        .reportZone(tz)
        .then(() => (this.lastZone = tz))
        .catch(() => {
          /* offline or signed out: try again next time */
        });
    };
    report();
    document.addEventListener('visibilitychange', () => {
      if (!document.hidden) report();
    });
    window.addEventListener('online', report);
  }

  /** Leave the share screen: back to the normal address (so a reload does not re-save) and on to `hash`. */
  finishShare(hash = '#/'): void {
    this.share = null;
    history.replaceState(null, '', '/' + hash);
    this.route = parseRoute(location.hash);
    this.rememberPlace();
  }

  /** Send sentences that were said while offline (see lib/say.ts), then show what they added. */
  async sendWaitingSentences(): Promise<void> {
    const id = this.user?.id;
    if (!id || this.buildMismatch) return; // a page that is not the server's build sends nothing
    try {
      const q = new SayQueue(localStorage, `todone.say.${id}`);
      if (q.size === 0) return;
      await this.engine?.sendPending(); // what was changed offline too goes first, as it can decide where these land
      const r = await flushSays(this.api, q);
      if (r.sent > 0) void this.engine?.sync();
    } catch {
      /* storage blocked or offline: try again next time */
    }
  }

  /** Save where the person is, so a relaunch can put them back (see lib/place.ts). */
  private rememberPlace(): void {
    const id = this.user?.id;
    if (!id || !worthRemembering(location.hash)) return;
    try {
      localStorage.setItem(placeKey(id), isLaunch(location.hash) ? '#/' : location.hash);
    } catch {
      /* private mode or full: not worth failing over */
    }
  }

  /** On a fresh launch at the front door, go back to the last list, task or view. */
  private restorePlace(): void {
    const id = this.user?.id;
    const e = this.engine;
    if (!id || !e) return;
    let saved: string | null = null;
    try {
      saved = localStorage.getItem(placeKey(id));
    } catch {
      /* ignore */
    }
    const steps = planRestore(saved, location.hash, {
      list: (l) => e.listIds().includes(l),
      task: (l, t) => {
        const task = e.task(t);
        return !!task && !task.deleted && task.listId === l;
      },
    });
    for (const h of steps) {
      if (h === steps[steps.length - 1] && /\/t\//.test(h)) this.sheetDepth = 1; // Back closes the sheet
      if (h !== location.hash) this.restored.add(h); // setting the address it already has raises no event
      location.hash = h;
    }
    this.route = parseRoute(location.hash);
  }

  /** Fetch the review inbox. Ordering changes are not worth anyone's attention, so they are cleared quietly. */
  async loadConflicts(): Promise<void> {
    try {
      const all = await this.api.conflicts();
      const order = all.filter((c) => c.field === 'position');
      for (const c of order) void this.api.dismissConflict(c.id).catch(() => {});
      this.conflicts = all.filter((c) => c.field !== 'position');
    } catch {
      /* offline or signed out: keep what we have */
    }
  }

  /**
   * How many task details were opened from inside the app (each is a history entry, so Back closes one) rather than by
   * arriving on a link. While there are any, the list behind them stays at the level it was showing; only a link
   * lands on a task's own level.
   */
  sheetDepth = $state(0);
  /** The level the open list is showing (set by ListView), so details opened from it keep it. */
  shownZoom: string | null = $state(null);

  /** The zoom level being looked at in this list right now, if any (so details opened from it keep it). */
  private zoomHere(listId: string): string | undefined {
    return this.route.name === 'list' && this.route.id === listId ? (this.shownZoom ?? undefined) : undefined;
  }

  /** Go into a task: its subtasks become the page. A real history entry, so Back goes up a level. */
  zoomInto(listId: string, taskId: string): void {
    location.hash = listHash(listId, { zoom: taskId });
  }

  /** The task whose row should get the focus when the page next shows its level (set when going up with the keyboard). */
  focusAfter: string | null = $state(null);

  /** The task whose page was opened to give it its first subtask: its add box takes the cursor (see ListView). */
  addUnder: string | null = null;
  /** The › on a task with nothing under it. */
  addFirstSubtask(listId: string, taskId: string): void {
    this.addUnder = taskId;
    primeKeyboard();
    this.zoomInto(listId, taskId);
  }

  /** A short message for screen readers, spoken without moving anything (an arrow key moved a task, a task was ticked). */
  live = $state('');
  announce(message: string): void {
    // The same words twice in a row would not be spoken again, so the repeat is told apart by an invisible suffix.
    this.live = this.live === message ? `${message}\u200b` : message;
  }

  /** Up one level from the task being looked at (to its parent, or to the top of the list). False when already at the top. */
  goUp(): boolean {
    const r = this.route;
    if (r.name !== 'list' || !r.zoom || !this.engine) return false;
    const here = this.engine.task(r.zoom);
    this.focusAfter = r.zoom;
    location.hash = listHash(r.id, { zoom: here?.parentId ?? null });
    return true;
  }

  // What can be done to one task from more than one screen (its menu, its details, its own page, the keyboard): each
  // is here once, so it behaves and reads the same wherever it is done.

  /** Keep a task as a shortcut, or stop, with an Undo. */
  /**
   * Set a reminder, or (with `replacing`) change one. The same time is never set twice; either way the person is told,
   * with an Undo.
   */
  remind(taskId: string, iso: string, repeat: Repeat = '', days: number[] = [], mode: 'follow' | 'fixed' = 'follow', replacing?: ReminderEntry): void {
    this.run(() => {
      if (replacing?.fromUser) return this.moveGivenReminder(replacing, iso);
      const target = this.remindFor;
      const others = this.engine!.reminderEntriesShown(taskId).filter((r) => r.id !== replacing?.id && r.fromUser === null && (r.forUser === this.engine!.userId ? null : (r.forUser ?? null)) === target);
      const when = describeWhen(iso, this.nowMs);
      if (sameReminder(others, iso, repeat, days)) return this.say(`Already set${target ? ` for ${this.engine!.personLabel(target)}` : ''} · ${when}`);
      const id = this.engine!.addReminder(taskId, iso, repeat, days, mode, target);
      this.reminderSaved(taskId, id, when, replacing, target);
    });
  }

  /**
   * A reminder somebody else made for this person: they can move it to when they can do it, but it stays that
   * reminder, from that person (not a copy of their own), and keeps the way it repeats.
   */
  private moveGivenReminder(r: ReminderEntry, iso: string): void {
    const was = r.at;
    const when = describeWhen(iso, this.nowMs);
    this.engine!.updateReminder(r.id, { at: iso });
    this.say(`Reminder moved · ${when}`, () => this.run(() => was && this.engine!.updateReminder(r.id, { at: was })));
  }

  /** "On the due day" at this clock time, which then follows the due date. */
  remindOnDue(taskId: string, clock: string, replacing?: ReminderEntry): void {
    this.run(() => {
      const due = this.engine!.task(taskId)?.due;
      if (!due) return;
      const target = this.remindFor;
      const when = `${describeDay(due, this.today())} at ${clockLabel(clock)}`;
      if (this.engine!.reminderEntriesShown(taskId).some((r) => r.id !== replacing?.id && r.fromUser === null && (r.forUser ?? null) === target && r.onDue === clock)) return this.say(`Already set${target ? ` for ${this.engine!.personLabel(target)}` : ''} · ${when}`);
      const id = this.engine!.addDueReminder(taskId, clock, target);
      this.reminderSaved(taskId, id, when, replacing, target);
    });
  }

  private reminderSaved(taskId: string, id: string, when: string, replaced?: ReminderEntry, target: string | null = null): void {
    if (replaced) this.engine!.removeReminder(replaced.id);
    this.say(`Reminder ${replaced ? 'changed' : 'set'}${target ? ` for ${this.engine!.personLabel(target)}` : ''} · ${when}`, () =>
      this.run(() => {
        this.engine!.removeReminder(id);
        if (!replaced) return;
        if (replaced.onDue) this.engine!.addDueReminder(taskId, replaced.onDue, replaced.forUser);
        else if (replaced.at) this.engine!.addReminder(taskId, replaced.at, replaced.repeat, replaced.days, replaced.tzMode === 'fixed' ? 'fixed' : 'follow', replaced.forUser);
      }),
    );
  }

  /**
   * Hand someone the address of a list, or of a task's own page (a sublist). On a phone or tablet that opens the share
   * sheet; with a mouse it goes on the clipboard. The link gives nobody access: only people on the list can open it.
   */
  async shareLink(listId: string, zoom: string | null, title: string): Promise<void> {
    const url = `${location.origin}/${listHash(listId, { zoom })}`;
    const touch = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches;
    if (touch && typeof navigator.share === 'function') {
      try {
        await navigator.share({ title, url });
        return;
      } catch (e) {
        if ((e as Error)?.name === 'AbortError') return; // the share sheet was closed: nothing to say
      }
    }
    try {
      await navigator.clipboard.writeText(url);
      this.say('Link copied. Only people on this list can open it');
    } catch {
      this.say('Could not copy; your browser did not allow it');
    }
  }

  togglePinned(taskId: string): void {
    this.run(() => {
      const on = !this.engine!.isTaskPinned(taskId);
      this.engine!.setTaskPinned(taskId, on);
      this.say(on ? 'Pinned: find it on the home screen' : 'Shortcut removed', () => this.run(() => this.engine!.setTaskPinned(taskId, !on)));
    });
  }

  /** Keep a task on top of its level, or stop. */
  toggleOnTop(taskId: string): void {
    this.run(() => {
      const t = this.engine!.task(taskId);
      if (!t) return;
      const on = !t.onTop;
      this.engine!.setOnTop(taskId, on);
      this.say(on ? 'Kept on top' : 'No longer kept on top', () => this.run(() => this.engine!.setOnTop(taskId, !on)));
    });
  }

  /** Put tasks in a category, or (null) in none, with an Undo. */
  setCategory(ids: string[], categoryId: string | null): void {
    this.run(() => {
      const { count, undo } = this.engine!.setCategory(ids, categoryId);
      if (count === 0) return;
      const name = categoryId ? this.engine!.category(categoryId)?.name : '';
      const message = categoryId
        ? count === 1 ? `Category: ${name}` : `Category set on ${count} tasks: ${name}`
        : count === 1 ? 'Category removed' : `Category removed from ${count} tasks`;
      this.say(message, () => this.run(undo));
    });
  }

  /** A copy of a task (and what is under it) right after it, with an Undo. */
  duplicateTask(taskId: string): void {
    this.run(() => {
      const { undo } = this.engine!.duplicate(taskId);
      this.say('Copied', () => this.run(undo));
    });
  }

  /** Delete a task (and what is under it), with an Undo in the message. */
  deleteTask(taskId: string): void {
    const e = this.engine;
    const t = e?.task(taskId);
    if (!e || !t) return;
    const below = e.descendants(taskId).length;
    this.run(() => {
      const undo = e.deleteTask(taskId);
      const message = below > 0 ? `Deleted “${t.title}” and ${below} subtask${below === 1 ? '' : 's'}` : `Deleted “${t.title}”`;
      this.say(alsoDone(message, undo.also), () => this.run(undo));
    });
  }

  /**
   * The task just tapped on a phone, where its details rise over the screen: they open with the cursor in its name,
   * ready to change. Not on a wide screen: there they sit beside the list, and taking the cursor would swallow the
   * keyboard shortcuts.
   */
  editName: string | null = null;
  tapToEdit(taskId: string): void {
    if (isWide()) return;
    this.editName = taskId;
    primeKeyboard();
  }

  /** Open a task's details. It is a real history entry, so the Back button closes it. The zoom level stays. */
  openTask(listId: string, taskId: string): void {
    if (this.peek !== null && this.route.name !== 'list') {
      this.peek = taskId; // moving around inside the details beside a page across lists
      return;
    }
    const hash = listHash(listId, { zoom: this.zoomHere(listId), task: taskId });
    // On a wide screen the details sit beside the list, so another task can be clicked while they are open. That is
    // changing what the one panel shows, not opening a second: it takes the place of the last in the history, so one
    // close (or Back) shuts the panel instead of showing each task looked at on the way.
    if (isWide() && this.route.name === 'list' && this.route.id === listId && this.route.task) {
      location.replace(hash);
      return;
    }
    this.sheetDepth++;
    location.hash = hash;
  }

  /**
   * A task tapped on a page that shows tasks from many lists (Today, Search, Reminders). With nothing under it, its
   * details open over its level of its list, and closing them comes back here; otherwise the link goes to its page.
   */
  openFromView(ev: MouseEvent, listId: string, taskId: string): void {
    const e = this.engine;
    if (!e || ev.defaultPrevented || ev.button !== 0 || ev.ctrlKey || ev.metaKey || ev.shiftKey || ev.altKey) return;
    const t = e.task(taskId);
    if (!t || e.tasks(listId, taskId).length > 0) return;
    ev.preventDefault();
    this.openDetailsFromView(listId, taskId);
  }

  /** A task's details, from a page across lists: its list opens at the level the task is on. */
  openDetailsFromView(listId: string, taskId: string): void {
    const e = this.engine!;
    const t = e.task(taskId);
    if (!t) return;
    if (isWide() && this.route.name !== 'list') {
      this.peek = taskId; // beside the page, so the person keeps their place
      return;
    }
    if (e.canEdit(listId)) this.tapToEdit(taskId);
    this.sheetDepth++;
    location.hash = listHash(listId, { zoom: t.parentId, task: taskId });
  }

  /** Close the details. `zoom` is the level to land on when there is no history entry to go back to. */
  closeTask(listId: string, zoom?: string | null): void {
    if (this.sheetDepth > 0) {
      this.sheetDepth--;
      history.back();
    } else {
      // Opened from a link: there is no entry to go back to, so replace this one.
      history.replaceState(null, '', listHash(listId, { zoom }));
      this.route = parseRoute(location.hash);
    }
  }

  /** The day it was when the clock was last looked at. Reading it is what makes a screen redraw when the day turns. */
  private day = $state(localDay(Date.now()));

  /** Look at the clock: every 30 seconds, and on coming back to the app (timers are held back while it is away). */
  tick(): void {
    this.nowMs = Date.now();
    this.day = localDay(this.nowMs);
  }

  today(): string {
    void this.day;
    return localDay(Date.now());
  }

  say(text: string, undo?: () => void, label = 'Undo'): void {
    clearTimeout(this.toastTimer);
    this.toast = { id: ++this.toastSeq, text, undo, label };
    this.toastTimer = setTimeout(() => (this.toast = null), undo ? 8000 : 4000);
  }

  dismissToast(): void {
    clearTimeout(this.toastTimer);
    this.toast = null;
  }

  /** Add a task typed as a sentence; `said` carries the date, time and repeat found in it (see lib/spoken.ts). */
  addTyped(listId: string, text: string, said: Spoken | null, parent?: string | null, assignee?: string, bottom = false, category?: string): boolean {
    let ok = true;
    this.run(() => {
      try {
        const made = this.engine!.addTask(listId, said ? said.text : text, { ...(parent ? { parent } : {}), ...(bottom ? { index: -1 } : {}), ...(assignee ? { assignee } : {}), ...(said ? { due: said.due || null, repeat: said.repeat, repeatEvery: said.every, repeatDays: said.days } : {}) });
        if (made && said?.remind) this.engine!.addReminder(made, said.remind.toISOString());
        if (made && category) this.engine!.setCategory([made], category);
        if (made === null) {
          this.say("Couldn't place that task; try again.");
          ok = false;
        }
      } catch (e) {
        ok = false;
        throw e;
      }
    });
    return ok;
  }

  /**
   * Someone else finished tasks on a list we share. Say so briefly, unless this device turned that off, and never
   * over a message that offers Undo (that is the person's own last action, and Undo is only there for a few seconds).
   */
  announceOthersDone(events: OthersDone[]): void {
    const e = this.engine;
    if (!e || events.length === 0 || !showOthersDone() || this.toast?.undo) return;
    this.say(describeOthersDone(events, (u) => e.personName(u), (l) => e.listName(l)));
  }

  /** Someone gave this person tasks on a shared list. Same rules as announceOthersDone. */
  announceAssigned(events: OthersDone[]): void {
    const e = this.engine;
    if (!e || events.length === 0 || !showOthersDone() || this.toast?.undo) return;
    this.say(describeAssignedToMe(events, (u) => e.personName(u), (l) => e.listName(l)));
  }

  /** Tick or untick a task; a repeating one moves to its next date instead, and says so (with Undo). */
  toggleDone(id: string, done: boolean): void {
    this.run(() => {
      const r = this.engine!.complete(id, done, this.today());
      const message = describeCompletion(r, this.today());
      if (message) this.say(message, () => this.run(r.undo));
    });
  }

  /** Run a user action, turning a refusal (e.g. read-only list) into a message instead of a crash. */
  run(fn: () => void): void {
    try {
      fn();
    } catch (e) {
      this.say((e as Error).message);
    }
  }

  /**
   * Throw away this device's copy and start afresh from the server: the way out when it cannot be opened. Anything
   * never sent goes with it, so it asks first.
   */
  async resetDevice(): Promise<void> {
    const id = this.user?.id;
    if (!id) return;
    if (!confirm('Remove ToDone’s copy on this device and download everything again? Changes made here that never reached the server will be lost.')) return;
    this.engine?.stop();
    this.engine?.close();
    this.engine = null;
    const gone = await new Promise<boolean>((done) => {
      indexedDB.deleteDatabase(`todone-${id}-files`);
      const q = indexedDB.deleteDatabase(`todone-${id}`);
      q.onsuccess = () => done(true);
      q.onerror = q.onblocked = () => done(false);
    });
    if (gone) this.restart();
    else this.error = 'The copy on this device could not be removed. Close the other ToDone windows and try again.';
  }

  /** Make this picture the person's own (any image file; it is cut square and shrunk first). */
  async setAvatar(file: Blob): Promise<void> {
    const me = await this.api.setAvatar(await squareJpeg(file));
    this.rememberMe(me);
  }

  async removeAvatar(): Promise<void> {
    await this.api.clearAvatar();
    if (this.user) this.rememberMe({ ...this.user, avatarV: undefined });
  }

  private rememberMe(me: Me): void {
    this.user = me;
    localStorage.setItem(USER_KEY, JSON.stringify(me));
  }

  async signOut(): Promise<void> {
    // What would be lost: changes not sent, and sentences said while offline.
    const pending = (this.engine?.status.pending ?? 0) + (this.user ? new SayQueue(localStorage, `todone.say.${this.user.id}`).size : 0);
    if (pending > 0 && !confirm(`${pending} change${pending === 1 ? '' : 's'} on this device have not synced yet and will be lost. Sign out anyway?`)) return;
    try {
      // Stop reminders reaching this device for the person signing out.
      await disablePush(this.api).catch(() => {});
      await this.api.logout();
    } catch {
      this.say('Connect to the internet to sign out.');
      return;
    }
    const id = this.user?.id;
    this.engine?.stop();
    this.engine?.close();
    this.engine = null;
    if (id) {
      indexedDB.deleteDatabase(`todone-${id}`); // nothing of theirs stays on a shared device
      indexedDB.deleteDatabase(`todone-${id}-files`); // and that includes the files they opened
    }
    void clearSharedFiles().catch(() => {}); // files shared to the app and not yet placed
    localStorage.removeItem(USER_KEY);
    if (id) localStorage.removeItem(placeKey(id));
    if (id) localStorage.removeItem(`todone.say.${id}`); // what was said, in words
    this.user = null;
    this.phase = 'signedOut';
  }
}

export const app = new App();
