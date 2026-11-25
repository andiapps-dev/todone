// "Everyone / Me / a person": one choice for the whole app on this device, used by Today, Upcoming, Important and
// shared lists so it means the same thing everywhere. "Me" shows only what is mine: assigned to me, or on a list only
// I use (nobody can be assigned there, and nobody else could be doing it). A person narrows to what is assigned to
// them. Only Everyone / Me is remembered: a person is picked for the moment.
const KEY = 'todone.view.justme';

/** 'all', 'me', or a person's user id. */
export type Whose = string;

export interface Person {
  id: string;
  name: string;
  count: number;
}

export function getWhose(): Whose {
  try {
    return localStorage.getItem(KEY) === '1' ? 'me' : 'all';
  } catch {
    return 'all';
  }
}

/** Remembers Everyone or Me; a person is not remembered. */
export function setWhose(v: Whose): void {
  if (v !== 'all' && v !== 'me') return;
  try {
    localStorage.setItem(KEY, v === 'me' ? '1' : '0');
  } catch {
    /* not remembered */
  }
}

/** The other people with something assigned on a page, with how many each, by name. */
export function peopleOf(items: { assignee?: string | null; assigneeName?: string; assignedToOther?: boolean }[]): Person[] {
  const by = new Map<string, Person>();
  for (const i of items) {
    if (!i.assignedToOther || !i.assignee) continue;
    const p = by.get(i.assignee) ?? { id: i.assignee, name: i.assigneeName || 'Someone', count: 0 };
    p.count++;
    by.set(i.assignee, p);
  }
  return [...by.values()].sort((a, b) => a.name.localeCompare(b.name));
}

/** What to filter by: a person who is no longer on the page means Everyone. */
export function effectiveWhose(w: Whose, people: Person[]): Whose {
  return w === 'all' || w === 'me' || people.some((p) => p.id === w) ? w : 'all';
}

/** Does an item (assigned to `assignee`, or null; `mine` as Me means it) belong with this choice? */
export function belongs(w: Whose, assignee: string | null | undefined, mine: boolean | undefined): boolean {
  if (w === 'all') return true;
  if (w === 'me') return mine === true;
  return assignee === w;
}

export interface Badge {
  short: string;
  color: string;
}

const COLORS = ['#f59e0b', '#60a5fa', '#c084fc', '#f472b6', '#34d399', '#fb923c', '#a3e635', '#22d3ee'];

function hash(s: string): number {
  let h = 0;
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return h;
}

/**
 * Small coloured initials instead of names, once there are three or more other people on a page (names would crowd
 * a row). Two people who share an initial get two letters. `null` means: show names.
 */
export function badgesFor(people: Person[]): Map<string, Badge> | null {
  if (people.length < 3) return null;
  const first = new Map<string, number>();
  for (const p of people) first.set(initial(p.name, 1), (first.get(initial(p.name, 1)) ?? 0) + 1);
  const out = new Map<string, Badge>();
  const used = new Set<number>();
  for (const p of people) {
    // A colour from the person's id, so it is usually the same everywhere; the next free one if two people on this page collide.
    let c = hash(p.id) % COLORS.length;
    while (used.has(c) && used.size < COLORS.length) c = (c + 1) % COLORS.length;
    used.add(c);
    out.set(p.id, { short: initial(p.name, (first.get(initial(p.name, 1)) ?? 0) > 1 ? 2 : 1), color: COLORS[c] });
  }
  return out;
}

function initial(name: string, n: number): string {
  const s = [...name.trim()].slice(0, n).join('');
  return n === 1 ? s.toUpperCase() : s.charAt(0).toUpperCase() + s.slice(1).toLowerCase();
}
