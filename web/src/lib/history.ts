// What the server's task history says, in words. The entries are fetched when someone opens History (they are not
// synced); this only turns them into sentences, so it needs no server and no page.
import { describeTaskRepeat } from './recurtask';
import { describeDay } from './when';

export interface HistoryEntry {
  id: number;
  /** Who did it; absent for someone no longer known. */
  userId?: string;
  name?: string;
  /** A task field, or 'created', 'moved' or 'ticked' (a repeating task completed). */
  field: string;
  old?: unknown;
  new?: unknown;
  /** When they did it (RFC 3339). */
  at: string;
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
  people: Record<string, string>;
  category: (id: string) => string | undefined;
  /** The list's name, or undefined for one this person does not have. */
  list: (id: string) => string | undefined;
  /** The task's own list, to tell a move between lists from one within it. */
  listId: string;
}

export interface HistoryLine {
  who: string;
  /** What they did, to follow the name: "changed the due date from Today to Friday". */
  did: string;
  /** Longer text folded under the line (notes, a link). */
  detail?: { label: string; text: string }[];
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
}

const repeats = (v: unknown): string => {
  const r = v as Repeat;
  return describeTaskRepeat(r.repeat, r.every, r.days).replace(/^(Every|Monthly)/, (w) => w.toLowerCase());
};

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

  switch (e.field) {
    case 'created':
      return line(`created it as ${quoted(e.new)}`);
    case 'moved': {
      const from = text(e.old);
      if (from && from !== names.listId) return line(`moved it from ${names.list(from) ?? 'another list'}`);
      return line('moved it');
    }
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
    case 'deleted':
      return line(e.new ? 'deleted it' : 'restored it');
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
