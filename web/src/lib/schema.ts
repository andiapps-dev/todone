// Synced entity schemas and field validators. Port of internal/merge/schema.go.
// Anything not listed here is rejected, so a client can never write fields the
// server owns.

import { TYPE_ATTACHMENT, TYPE_CATEGORY, TYPE_LIST, TYPE_LISTPREF, TYPE_REMINDER, TYPE_TASK } from './types';
import { valid as validPosition } from './fracindex';

export interface FieldSpec {
  immutable?: boolean;
  required?: boolean;
  validate?: (v: unknown) => string | null; // error message, or null if fine
}

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export const validId = (s: unknown): s is string => typeof s === 'string' && UUID_RE.test(s);

const runes = (s: string): number => [...s].length; // code points, as Go's RuneCountInString

const str =
  (min: number, max: number) =>
  (v: unknown): string | null => {
    if (typeof v !== 'string') return 'must be a string';
    if (v.includes('\u0000')) return 'must not contain a NUL character';
    const n = runes(v);
    return n < min || n > max ? `length must be ${min}-${max}` : null;
  };

const enc = new TextEncoder();

/** A saved link: an http(s) address with a host, no spaces or control characters, no login in it. Mirrors Go's CheckURL. */
const httpUrl = (v: unknown): string | null => {
  if (typeof v !== 'string') return 'must be a string';
  const bytes = enc.encode(v).length;
  if (bytes < 1 || bytes > 2048) return 'must be 1-2048 characters';
  if (/[\u0000-\u0020\u007f]/.test(v)) return 'must not contain spaces or control characters';
  // The browser's parser forgives "https:///x" (and backslashes) and invents a host; Go does not.
  if (!/^https?:\/\/[^/?#\\]/i.test(v)) return 'must be an http or https address';
  let u: URL;
  try {
    u = new URL(v);
  } catch {
    return 'must be an http or https address';
  }
  if ((u.protocol !== 'http:' && u.protocol !== 'https:') || u.hostname === '' || u.username !== '' || u.password !== '') return 'must be an http or https address';
  return null;
};

/** What can run script, read files or reach into the browser or system when opened, so is never saved as a link. Mirrors Go's blockedSchemes. */
const BLOCKED_SCHEMES = new Set([
  'javascript', 'data', 'vbscript', 'file', 'blob', 'filesystem', 'about', 'view-source', 'chrome', 'chrome-extension',
  'chrome-untrusted', 'chrome-search', 'moz-extension', 'resource', 'intent', 'jar', 'search-ms', 'search',
]);
const APP_LINK = /^([A-Za-z][A-Za-z0-9+.-]{1,31}):\/\/(.+)$/s;

/**
 * A task's link: an http(s) address (as above), or a link into another app such as nn://note/69d90b5a50197fd9aac516dd.
 * Mirrors Go's CheckLink.
 */
export const linkUrl = (v: unknown): string | null => {
  if (typeof v !== 'string') return 'must be a string';
  const bytes = enc.encode(v).length;
  if (bytes < 1 || bytes > 2048) return 'must be 1-2048 characters';
  if (/[\u0000-\u0020\u007f]/.test(v)) return 'must not contain spaces or control characters';
  const m = APP_LINK.exec(v);
  if (!m || /^https?$/i.test(m[1])) return httpUrl(v) === null ? null : 'must be a web address or a link into an app, like nn://note/123';
  const scheme = m[1].toLowerCase();
  if (BLOCKED_SCHEMES.has(scheme) || scheme.startsWith('ms-')) return `links that start with ${scheme}:// are not allowed`;
  const authority = m[2].replace(/[?#]/g, '/').split('/')[0];
  if (authority.includes('@')) return 'must not contain a login';
  return null;
};

/**
 * The task fields a list's helper (role `helper`) may write: they act on the tasks that are there (tick them, give them to someone,
 * set the date and notes) but cannot add, delete, rename, move or reorder them. Mirrors Go's merge.HelperTaskFields;
 * the conformance vectors fail if the two disagree. The server refuses anything else, so the app hides it.
 */
export const HELPER_TASK_FIELDS: ReadonlySet<string> = new Set(['completed', 'assignee', 'due_date', 'last_done', 'description']);

/** Colours a list can be given (empty = none), and ways finished tasks can be shown. */
export const LIST_COLORS = ['', 'red', 'orange', 'yellow', 'green', 'teal', 'blue', 'purple', 'pink', 'gray'] as const;
export const REPEATS = ['', 'daily', 'weekly', 'monthly'] as const;
/** How a task's due date can repeat (a reminder cannot repeat yearly). */
export const TASK_REPEATS = ['', 'daily', 'weekly', 'monthly', 'yearly'] as const;
/** The ways one person can have a list sorted ('manual' is the list's own order). */
export const SORT_MODES = ['manual', 'alpha', 'due', 'status'] as const;
export const DONE_MODES = ['', 'group', 'bottom', 'hide'] as const;
/** The colours a category can have. Must equal CategoryColors in internal/merge/schema.go. */
export const CATEGORY_COLORS = ['red', 'orange', 'yellow', 'green', 'teal', 'blue', 'purple', 'pink', 'gray', 'amber', 'rose'] as const;
/** The ones offered when choosing: the list colours. Amber and rose are only kept for categories made before. */
export const CATEGORY_CHOICES = CATEGORY_COLORS.slice(0, 9);
/** How many live categories one list can have, and the longest name. Must equal MaxCategories and MaxCategoryName in internal/merge/schema.go. */
export const MAX_CATEGORIES = 30;
export const MAX_CATEGORY_NAME = 60;

const oneOf =
  (allowed: readonly string[]) =>
  (v: unknown): string | null => {
    if (typeof v !== 'string') return 'must be a string';
    return allowed.includes(v) ? null : 'not an allowed value';
  };

/** A list of up to 31 whole numbers from -1 to 31 (0 is Sunday for weekly reminders). */
/** "HH:MM", 24-hour, or empty. */
const clockTime = (v: unknown): string | null => {
  if (typeof v !== 'string') return 'must be a string';
  if (v === '') return null;
  return /^([01]\d|2[0-3]):[0-5]\d$/.test(v) ? null : 'must look like 09:00';
};

const dayList = (v: unknown): string | null => {
  if (!Array.isArray(v)) return 'must be a list of whole numbers';
  if (v.length > 31) return 'at most 31 days';
  return v.every((x) => typeof x === 'number' && Number.isInteger(x) && x >= -1 && x <= 31) ? null : 'days must be from -1 to 31';
};

/** How many shortcuts one list can give one person. */
export const MAX_PINS = 50;

const idList = (v: unknown): string | null => {
  if (!Array.isArray(v)) return 'must be a list of ids';
  if (v.length > MAX_PINS) return `at most ${MAX_PINS}`;
  return v.every((x) => typeof x === 'string' && UUID_RE.test(x)) ? null : 'each must be a lower-case UUID';
};

const intBetween =
  (lo: number, hi: number) =>
  (v: unknown): string | null =>
    typeof v === 'number' && Number.isInteger(v) && v >= lo && v <= hi ? null : `must be a whole number from ${lo} to ${hi}`;

/** The turns an attachment can be shown at, in degrees clockwise (internal/merge AttachmentRotations). */
export const ATTACHMENT_ROTATIONS = [0, 90, 180, 270];
export const MAX_ATTACHMENT_NAME = 255;
const rotation = (v: unknown): string | null => (typeof v === 'number' && ATTACHMENT_ROTATIONS.includes(v) ? null : `must be one of ${JSON.stringify(ATTACHMENT_ROTATIONS)}`);
const sha256Hex = (v: unknown): string | null => (typeof v === 'string' && /^[0-9a-f]{64}$/.test(v) ? null : 'must be a SHA-256 in lower-case hex');

const boolean = (v: unknown): string | null => (typeof v === 'boolean' ? null : 'must be true or false');

const uuid = (v: unknown): string | null => {
  if (typeof v !== 'string') return 'must be a string';
  return UUID_RE.test(v) ? null : 'must be a lower-case UUID';
};

const daysIn = (y: number, m: number): number => {
  if (m === 2) return (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0 ? 29 : 28;
  return [4, 6, 9, 11].includes(m) ? 30 : 31;
};

const date = (v: unknown): string | null => {
  if (typeof v !== 'string') return 'must be a string';
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v);
  if (!m) return 'must be a date like 2026-11-19';
  const [y, mo, d] = [Number(m[1]), Number(m[2]), Number(m[3])];
  return mo >= 1 && mo <= 12 && d >= 1 && d <= daysIn(y, mo) ? null : 'must be a date like 2026-11-19';
};

// The times that may be stored, the same as the server's (merge.TimestampPattern): RFC 3339 with 'T', a year from
// 1900, optional fractional seconds, and 'Z' or an offset no further than 14 hours from UTC.
const timestamp = (v: unknown): string | null => {
  if (typeof v !== 'string') return 'must be a string';
  const m = /^((?:19|[2-9]\d)\d{2})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(\.\d{1,9})?(Z|[+-](?:0\d|1[0-3]):[0-5]\d|[+-]14:00)$/.exec(v);
  const bad = 'must be an RFC 3339 timestamp';
  if (!m) return bad;
  const [y, mo, d, h, mi, s] = [m[1], m[2], m[3], m[4], m[5], m[6]].map(Number);
  if (mo < 1 || mo > 12 || d < 1 || d > daysIn(y, mo) || h > 23 || mi > 59 || s > 59) return bad;
  return null;
};

// The longest ordering key, the same as the server's (merge.MaxPositionLength).
const MAX_POSITION_LENGTH = 2000;

const position = (v: unknown): string | null => {
  if (typeof v !== 'string') return 'must be a string';
  return v.length <= MAX_POSITION_LENGTH && validPosition(v) ? null : 'not a valid position key';
};

const nullable =
  (inner: (v: unknown) => string | null) =>
  (v: unknown): string | null =>
    v === null ? null : inner(v);

/**
 * How deep tasks may nest inside a list: 1 is a task directly in the list, 2 a subtask of it, and so on up to this
 * number. The server enforces it when a task is created; this copy lets the app refuse early and draw the right
 * screens. Must equal MaxTaskDepth in internal/merge/schema.go (a Go test checks they match).
 */
export const MAX_TASK_DEPTH = 10;

/** How long something a person deleted stays in the Trash before the server empties it (store.TrashDays). */
export const TRASH_DAYS = 30;

export const SCHEMAS: Record<string, Record<string, FieldSpec>> = {
  [TYPE_LIST]: {
    name: { required: true, validate: str(1, 200) },
    deleted: { validate: boolean },
    trashed: { validate: boolean }, // deleted by a person, so it is in the Trash for TRASH_DAYS
    // How the list looks, set by its owner and the same for everyone on it.
    color: { validate: oneOf(LIST_COLORS) },
    icon: { validate: str(0, 8) },
    done_mode: { validate: oneOf(DONE_MODES) },
    hide_done_subtasks: { validate: boolean },
  },
  [TYPE_TASK]: {
    list_id: { immutable: true, required: true, validate: uuid },
    parent_id: { immutable: true, validate: nullable(uuid) }, // null = top-level task
    title: { required: true, validate: str(1, 500) },
    description: { validate: str(0, 10000) },
    completed: { validate: boolean },
    important: { validate: boolean }, // starred; shared by everyone on the list
    on_top: { validate: boolean }, // kept above the others at its level while open; shared by everyone on the list
    category_id: { validate: nullable(uuid) }, // the category (of this list) it is in; null = none; shared by everyone on the list
    url: { validate: nullable(linkUrl) }, // a saved link (Review/Watch later), web or into another app; null = none
    due_date: { validate: nullable(date) },
    assignee: { validate: nullable(uuid) }, // who it is for (a list member's user id); null = nobody
    // A repeating task: completing it moves it to its next due date instead of finishing it (lib/recurtask.ts).
    repeat: { validate: oneOf(TASK_REPEATS) },
    repeat_every: { validate: intBetween(1, 99) }, // every N days / weeks / months / years
    repeat_days: { validate: dayList }, // weekly: weekdays 0 (Sun) to 6; monthly: 1 to 31 or -1 for the last day
    repeat_until: { validate: nullable(date) }, // the last day a repeating task may fall on; after it, completing it finishes it; null = never ends
    last_done: { validate: nullable(date) }, // the day it was last completed
    position: { required: true, validate: position },
    deleted: { validate: boolean },
    trashed: { validate: boolean }, // deleted by a person (not moved or undone), so it is in the Trash
    // Set on the copy that moving a task makes (a task's list and parent never change, so a move is a new task): the id
    // of the task it was, so its history carries on.
    moved_from: { immutable: true, validate: uuid },
  },
  // A category belongs to a list and is the same for everyone on it. Deleting one leaves its tasks pointing at it; they
  // show no category. Only editors and the owner change them.
  [TYPE_CATEGORY]: {
    list_id: { immutable: true, required: true, validate: uuid },
    name: { required: true, validate: str(1, MAX_CATEGORY_NAME) },
    color: { validate: oneOf(CATEGORY_COLORS) },
    position: { required: true, validate: position },
    deleted: { validate: boolean },
  },
  // An attachment belongs to a task in a list. The file is fixed once attached; its name, rotation and presence can change.
  [TYPE_ATTACHMENT]: {
    list_id: { immutable: true, required: true, validate: uuid },
    task_id: { immutable: true, required: true, validate: uuid },
    sha256: { immutable: true, required: true, validate: sha256Hex },
    size: { immutable: true, required: true, validate: intBetween(1, 2 ** 31 - 1) },
    mime: { immutable: true, validate: str(0, 255) },
    has_thumb: { immutable: true, validate: boolean }, // a small picture was kept for it (images)
    added_at: { immutable: true, required: true, validate: timestamp },
    name: { required: true, validate: str(1, MAX_ATTACHMENT_NAME) },
    rotation: { validate: rotation },
    deleted: { validate: boolean },
  },
  // A reminder belongs to the user who set it; the server fills in the owner.
  [TYPE_REMINDER]: {
    task_id: { immutable: true, required: true, validate: uuid },
    remind_at: { validate: nullable(timestamp) },
    repeat: { validate: oneOf(REPEATS) }, // how it repeats ('' = once)
    tz: { validate: str(0, 64) },
    tz_mode: { validate: oneOf(['', 'follow', 'fixed']) }, // 'follow': same clock time wherever the person is; 'fixed': stays on tz
    wall: { validate: clockTime }, // the clock time a following reminder fires at
    on_due: { validate: clockTime }, // "On the due day": the clock time it fires at on the task's due date (remind_at follows the date)
    repeat_days: { validate: dayList }, // weekly: weekdays 0 (Sun) to 6; monthly: 1 to 31 or -1 for the last day // the person's time zone, so a daily 9:00 stays 9:00 across daylight saving
    acked_for: { validate: nullable(timestamp) }, // the occurrence the person has acknowledged
    last_due: { validate: nullable(timestamp) }, // written by the server: the occurrence that just fired
    for_user: { validate: nullable(uuid) }, // whom it is for (someone else on the list); told while they are the task's assignee, else the person who set it
    deleted: { validate: boolean },
  },
  [TYPE_LISTPREF]: {
    list_id: { immutable: true, required: true, validate: uuid },
    add_bottom: { validate: boolean }, // what this person adds goes to the end, not the top
    pins: { validate: idList }, // tasks of this list this person keeps as shortcuts
    sort: { validate: oneOf(SORT_MODES) },
    pinned: { validate: boolean },
    archived: { validate: boolean },
    color: { validate: oneOf(LIST_COLORS) },
    icon: { validate: str(0, 8) },
    done_mode: { validate: oneOf(DONE_MODES) },
    hide_done_subtasks: { validate: boolean },
    group_by_category: { validate: boolean }, // this person has the list shown in sections by category (absent = yes, if it has any)
    none_after: { validate: intBetween(0, 30) }, // how many categories this person has before the "No category" section (absent = none: it is first)
  },
};
