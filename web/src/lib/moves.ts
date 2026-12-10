// Moving one task or several: which rows a destination shows, and doing the move with its message and Undo. The one
// place for this, used by the move screen (components/MovePicker.svelte) from a task's menu and from picking several.

import { alsoDone } from './completion';
import type { Engine, Task } from './engine';

export interface Moved {
  message: string;
  undo: () => void;
}

/** One line of a destination: a task you can move under, or (not pickable) where things are now. */
export interface PlaceRow {
  id: string;
  title: string;
  depth: number;
  /** `place` can be chosen; `parent` is where they all are already; `moving` is one of the tasks being moved. */
  kind: 'place' | 'parent' | 'moving';
}

/**
 * What is being moved: the picked tasks without anything whose parent (at any level) is picked too, since that one
 * travels with its parent; in the order they have where they are.
 */
export function moveRoots(e: Engine, ids: string[]): string[] {
  const live = ids.filter((id) => e.task(id) && !e.task(id)!.deleted);
  const picked = new Set(live);
  const first = live.length ? e.task(live[0])! : undefined;
  const order = new Map(first ? e.tasks(first.listId, first.parentId, 'manual').map((t, i) => [t.id, i] as const) : []);
  return live
    .filter((id) => {
      for (let p = e.task(id)!.parentId; p !== null; p = e.task(p)?.parentId ?? null) if (picked.has(p)) return false;
      return true;
    })
    .sort((a, b) => (order.get(a) ?? Number.MAX_SAFE_INTEGER) - (order.get(b) ?? Number.MAX_SAFE_INTEGER));
}

/** The list they are all in, or null when they come from more than one. */
export function commonList(e: Engine, ids: string[]): string | null {
  const lists = new Set(ids.map((id) => e.task(id)?.listId));
  return lists.size === 1 ? ([...lists][0] ?? null) : null;
}

/**
 * A destination list as it looks on screen, with where the moving tasks are now marked in place. Places that cannot
 * take every one of them (too deep, or inside one of them) are left out.
 */
export function placeRows(e: Engine, roots: string[], listId: string): PlaceRow[] {
  if (roots.length === 0) return [];
  const each = roots.map((id) => new Set(e.moveToListTargets(id, listId, true).map((t) => t.id)));
  const moving = new Set(roots);
  const parents = new Set(roots.map((id) => e.task(id)!.parentId));
  const parent = parents.size === 1 && commonList(e, roots) === listId ? [...parents][0] : null;
  const rows: PlaceRow[] = [];
  const walk = (under: string | null): void => {
    for (const t of e.tasks(listId, under)) {
      const row = (kind: PlaceRow['kind']): PlaceRow => ({ id: t.id, title: t.title, depth: e.depth(t.id), kind });
      if (moving.has(t.id)) {
        rows.push(row('moving')); // what is under it goes with it, so it is not shown
        continue;
      }
      if (t.id === parent) rows.push(row('parent'));
      else if (each.every((s) => s.has(t.id))) rows.push(row('place'));
      walk(t.id);
    }
  };
  walk(null);
  return rows;
}

/** Whether "Top of the list" would change anything. */
export function topWouldMove(e: Engine, roots: string[], listId: string): boolean {
  if (commonList(e, roots) !== listId) return true;
  if (roots.some((id) => e.task(id)!.parentId !== null)) return true;
  if (e.sortMode(listId) !== 'manual') return false; // a sorted list has no top of your own choosing
  return !roots.every((id) => e.placeInGroup(id) < roots.length);
}

const count = (n: number): string => `${n} tasks`;

/**
 * Move them to a list, under `parent` or (null) to the top of the list itself, keeping the order they had. Returns the
 * message and one Undo for the lot, or null if there was nothing to do.
 */
export function moveTasks(e: Engine, roots: string[], listId: string, parent: string | null = null): Moved | null {
  if (roots.length === 0) return null;
  const within = commonList(e, roots) === listId; // read before moving: moved tasks are new ones
  const listName = e.listName(listId);
  const parentTitle = parent ? (e.task(parent)?.title ?? '') : '';
  // The categories that will not be there: going to another list keeps a category only where it has one of the same name.
  const lost = new Set<string>();
  if (!within) {
    const there = e.categories(listId).map((c) => c.name.toLowerCase());
    for (const id of roots) {
      for (const t of [e.task(id)!, ...e.descendants(id)]) {
        const c = e.categoryOf(t);
        if (c && !there.includes(c.name.toLowerCase())) lost.add(c.name);
      }
    }
  }
  const undos: (() => void)[] = [];
  const from: (string | null)[] = []; // what they were under, looked at once they have all gone
  let reordered = 0;
  // Each lands on top, so they are moved last-first.
  for (const id of [...roots].reverse()) {
    const t = e.task(id)!;
    if (t.listId !== listId || t.parentId !== parent) {
      from.push(t.parentId);
      undos.push(e.moveTask(id, listId, parent, false).undo);
    } else if (parent === null && e.sortMode(listId) === 'manual') {
      // Already in the list itself: "top of the list" is a change of place.
      const was = e.tasks(listId, null, 'manual').findIndex((s) => s.id === id);
      if (e.placeInGroup(id) > 0) {
        e.reorder(id, 0);
        undos.push(() => e.reorder(id, was));
        reordered++;
      }
    }
  }
  if (undos.length === 0) return null;
  const moved = undos.length;
  const finished = e.finishEmptied(from);
  const what = roots.length === 1 ? '' : ` ${count(moved)}`;
  let message: string;
  if (reordered === moved) message = `Moved${what} to the top`;
  else if (!within) message = `Moved${what} to ${listName}${parent ? `, under “${parentTitle}”` : ''}`;
  else message = parent ? `Moved${what} under “${parentTitle}”` : `Moved${what} to the top level`;
  if (lost.size === 1) message += `. “${[...lost][0]}” is not a category in ${listName}, so those tasks have none`;
  else if (lost.size > 1) message += `. ${lost.size} of their categories are not in ${listName}, so those tasks have none`;
  return {
    message: alsoDone(message, finished.also),
    undo: () => {
      finished.undo();
      [...undos].reverse().forEach((u) => u());
    },
  };
}
