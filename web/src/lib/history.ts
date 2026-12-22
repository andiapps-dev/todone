// What the server's task history says, in words. The entries are fetched when someone opens History (they are not
// synced); this only turns them into sentences, so it needs no server and no page.
import { clockLabel } from './morning';
import { describeTaskRepeat } from './recurtask';
import { describeDay, describeWhen } from './when';

export interface HistoryEntry {
  id: number;
  /** Who did it; absent for someone no longer known. */
  userId?: string;
  name?: string;
  /** A task field, or 'created', 'moved', 'moved_out' (something under it went elsewhere), 'ticked' (a repeating task
   * completed), 'attachment' (a file added or removed; the name is in new or old) or 'reminder' (the reader's own). */
  field: string;
  old?: unknown;
  new?: unknown;
  /** The title of what this happened to, when that is something under the task. */
  sub?: string;
  /** Where a move was from and to; left out when the reader cannot see that list. */
  from?: HistoryPlace;
  to?: HistoryPlace;
  /** When they did it (RFC 3339). */
  at: string;
}

/** A list, and the title of the task something sat under there. */
export interface HistoryPlace {
  list: string;
  under?: string;
}

export interface HistoryPage {
  entries: HistoryEntry[];
  /** Names of the people that assignee values refer to. */
  people: Record<string, string>;
  /** The cursor for the older entries; absent when there are none. */
  next?: string;
}

/** What the sentences need that only this device knows. */
export interface HistoryNames {
  me: string;
  today: string;
  nowMs: number;
  people: Record<string, string>;
  category: (id: string) => string | undefined;
  /** The list's name, or undefined for one this person does not have. */
  list: (id: string) => string | undefined;
}

export interface HistoryLine {
  who: string;
  /** What they did, to follow the name: "changed the due date from Today to Friday". */
  did: string;
  /** Longer text folded under the line (notes, a link). */
  detail?: { label: string; text: string }[];
  /** Only the reader sees this entry. */
  mine?: boolean;
}

const text = (v: unknown): string => (typeof v === 'string' ? v : '');
const quoted = (v: unknown): string => `“${text(v)}”`;

function detail(e: HistoryEntry): HistoryLine['detail'] {
  const out = [
    { label: 'Before', text: text(e.old) },
    { label: 'After', text: text(e.new) },
  ].filter((d) => d.text !== '');
  return out.length ? out : undefined;
}

/** A value that was set, changed or taken away. */
function change(e: HistoryEntry, what: string, show: (v: unknown) => string): string {
  if (!e.old) return `set the ${what} to ${show(e.new)}`;
  if (!e.new) return `removed the ${what} (was ${show(e.old)})`;
  return `changed the ${what} from ${show(e.old)} to ${show(e.new)}`;
}

interface Repeat {
  repeat: string;
  every: number;
  days: number[];
  until?: string | null;
}

const repeats = (v: unknown): string => {
  const r = v as Repeat;
  return describeTaskRepeat(r.repeat, r.every, r.days, r.until).replace(/^(Every|Monthly)/, (w) => w.toLowerCase());
};

interface Reminder {
  at: string | null;
  onDue: string;
  repeat: string;
  days: number[];
}

function reminder(r: Reminder, nowMs: number): string {
  if (r.onDue) return `on the due day at ${clockLabel(r.onDue)}`;
  const when = describeWhen(r.at!, nowMs);
  if (!r.repeat) return `for ${when}`;
  return `repeating ${repeats({ repeat: r.repeat, every: 1, days: r.days })}, next ${when}`;
}

function reminderDid(e: HistoryEntry, nowMs: number): string {
  const was = e.old as Reminder | null;
  const is = e.new as Reminder | null;
  if (!was) return `added a reminder ${reminder(is!, nowMs)}`;
  if (!is) return `removed a reminder ${reminder(was, nowMs)}`;
  return `changed a reminder from ${reminder(was, nowMs).replace(/^for /, '')} to ${reminder(is, nowMs).replace(/^for /, '')}`;
}

type ListName = HistoryNames['list'];

const listCalled = (id: string, list: ListName): string => list(id) ?? 'another list';

/** The task itself was moved. */
function moved(e: HistoryEntry, list: ListName): string {
  const { from, to } = e;
  if (!from || !to) return 'moved it'; // from somewhere this person cannot see
  if (from.list !== to.list) return `moved it from ${listCalled(from.list, list)} to ${listCalled(to.list, list)}${to.under ? `, under “${to.under}”` : ''}`;
  if (from.under === to.under) return to.under ? `moved it along with “${to.under}”` : 'moved it';
  return to.under ? `moved it under “${to.under}”` : `moved it out from under “${from.under}” to the top of the list`;
}

/** Something under the task came, went or was ticked. */
function subDid(e: HistoryEntry, names: HistoryNames): string {
  const it = `the subtask “${e.sub}”`;
  const { from, to } = e;
  switch (e.field) {
    case 'created':
      return `added ${it}`;
    case 'completed':
      return `${e.new ? 'completed' : 'reopened'} ${it}`;
    case 'ticked':
      return e.new ? `completed ${it} (next due ${describeDay(text(e.new), names.today)})` : `completed ${it}`;
    case 'deleted':
      return `${e.new ? 'deleted' : 'restored'} ${it}`;
    case 'moved':
      if (from && from.list !== to?.list) return `moved ${it} here from ${listCalled(from.list, names.list)}`;
      if (from?.under && from.under !== to?.under) return `moved ${it} here from under “${from.under}”`;
      return `moved ${it} here`;
    case 'moved_out':
      if (!to) return `moved ${it} elsewhere`;
      if (from?.list !== to.list) return `moved ${it} to ${listCalled(to.list, names.list)}${to.under ? `, under “${to.under}”` : ''}`;
      return to.under ? `moved ${it} under “${to.under}”` : `moved ${it} to the top of the list`;
    default:
      return `changed ${it}`;
  }
}

export function describeEntry(e: HistoryEntry, names: HistoryNames): HistoryLine {
  const who = e.userId === names.me ? 'You' : (e.name ?? 'Someone');
  const person = (v: unknown): string => {
    const id = text(v);
    if (id === names.me) return who === 'You' ? 'yourself' : 'you';
    if (id === e.userId) return 'themselves';
    return names.people[id] ?? 'someone';
  };
  const day = (v: unknown): string => describeDay(text(v), names.today);
  const category = (v: unknown): string => names.category(text(v)) ?? 'a category';
  const line = (did: string, more?: HistoryLine['detail']): HistoryLine => ({ who, did, ...(more ? { detail: more } : {}) });

  if (e.sub) return line(subDid(e, names));
  switch (e.field) {
    case 'created':
      return line(`created it as ${quoted(e.new)}`);
    case 'moved':
      return line(moved(e, names.list));
    case 'title':
      return line(`renamed it from ${quoted(e.old)} to ${quoted(e.new)}`);
    case 'description':
      return line(!e.old ? 'added notes' : !e.new ? 'removed the notes' : 'changed the notes', detail(e));
    case 'completed':
      return line(e.new ? 'completed it' : 'reopened it');
    case 'ticked':
      return line(e.new ? `completed it (next due ${day(e.new)})` : 'completed it');
    case 'due_date':
      return line(change(e, 'due date', day));
    case 'repeat':
      if (!e.new) return line('stopped it repeating');
      return line(`set it to repeat ${repeats(e.new)}`);
    case 'assignee':
      if (!e.new) return line(e.old === e.userId ? 'unassigned themselves' : `unassigned ${person(e.old)}`);
      return line(`assigned it to ${person(e.new)}`);
    case 'category_id':
      if (!e.old) return line(`put it in ${category(e.new)}`);
      return line(change(e, 'category', category));
    case 'important':
      return line(e.new ? 'marked it Important' : 'removed Important');
    case 'on_top':
      return line(e.new ? 'kept it on top' : 'stopped keeping it on top');
    case 'url':
      return line(!e.old ? 'added a link' : !e.new ? 'removed the link' : 'changed the link', detail(e));
    case 'reminder':
      return { ...line(reminderDid(e, names.nowMs)), mine: true };
    case 'deleted':
      return line(e.new ? 'deleted it' : 'restored it');
    case 'attachment':
      return line(e.new ? `attached ${quoted(e.new)}` : `removed the file ${quoted(e.old)}`);
    default:
      return line('changed it'); // a kind a newer server records that this page does not know yet
  }
}

/** The entries (newest first) under "Today", "Yesterday" or the day's date, in this device's time. */
export function historyDays(entries: HistoryEntry[], today: string): { label: string; entries: HistoryEntry[] }[] {
  const out: { label: string; entries: HistoryEntry[] }[] = [];
  for (const e of entries) {
    const d = new Date(e.at);
    const two = (n: number) => String(n).padStart(2, '0');
    const label = describeDay(`${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`, today);
    if (out.at(-1)?.label !== label) out.push({ label, entries: [] });
    out.at(-1)!.entries.push(e);
  }
  return out;
}

export const clockOf = (at: string): string => new Date(at).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
