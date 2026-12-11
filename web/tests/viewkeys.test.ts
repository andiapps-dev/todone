// @vitest-environment jsdom
// The row keys on pages that show tasks from many lists (Today, Upcoming, Important...).
import { beforeEach, describe, expect, it, vi } from 'vitest';

const calls: string[] = [];
const task = { id: 't1', listId: 'L1', title: 'Pay rent', completed: false, important: false };
const can = { edit: true, work: true, open: false };

vi.mock('../src/app.svelte', () => ({
  app: {
    selecting: false,
    engine: {
      task: (id: string) => (id === 't1' ? task : undefined),
      canWork: () => can.work,
      canEdit: () => can.edit,
      hasOpenBelow: () => can.open,
      setImportant: (id: string, v: boolean) => calls.push(`star ${id} ${v}`),
    },
    run: (f: () => void) => f(),
    zoomInto: (l: string, id: string) => calls.push(`into ${l} ${id}`),
    toggleDone: (id: string, v: boolean) => calls.push(`done ${id} ${v}`),
    announce: (m: string) => calls.push(`say ${m}`),
    openDetailsFromView: (l: string, id: string) => calls.push(`details ${l} ${id}`),
    openActions: (id: string) => calls.push(`menu ${id}`),
    deleteTask: (id: string) => calls.push(`delete ${id}`),
  },
}));

import { app } from '../src/app.svelte';
import { onViewKey } from '../src/lib/viewkeys';

function page(): HTMLElement[] {
  document.body.innerHTML = `<ul class="tasks">
    <li class="task" data-id="t0"><button class="task-main">zero</button></li>
    <li class="task" data-id="t1"><button class="task-main">one</button></li>
    <li class="task" data-id="t2"><button class="task-main">two</button></li></ul>`;
  return [...document.querySelectorAll<HTMLElement>('li.task')];
}
function press(row: HTMLElement, key: string, init: KeyboardEventInit = {}): KeyboardEvent {
  const ev = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...init });
  row.querySelector('.task-main')!.dispatchEvent(ev);
  onViewKey(Object.defineProperty(ev, 'target', { value: row.querySelector('.task-main') }));
  return ev;
}
const settle = () => new Promise((r) => setTimeout(r, 0));

beforeEach(() => {
  calls.length = 0;
  Object.assign(task, { completed: false, important: false });
  Object.assign(can, { edit: true, work: true, open: false });
  (app as { selecting: boolean }).selecting = false;
});

describe('row keys on a page of tasks from many lists', () => {
  it('moves the focus between rows, to the first and to the last', async () => {
    const rows = page();
    press(rows[1], 'j');
    await settle();
    expect(document.activeElement).toBe(rows[2].querySelector('.task-main'));
    press(rows[1], 'k');
    await settle();
    expect(document.activeElement).toBe(rows[0].querySelector('.task-main'));
    press(rows[1], 'End');
    await settle();
    expect(document.activeElement).toBe(rows[2].querySelector('.task-main'));
    press(rows[1], 'Home');
    await settle();
    expect(document.activeElement).toBe(rows[0].querySelector('.task-main'));
  });

  it('goes into a task, ticks it, stars it, opens its details and its menu, and deletes it', () => {
    const rows = page();
    press(rows[1], 'ArrowRight');
    press(rows[1], 'x');
    press(rows[1], 's');
    press(rows[1], 'e');
    press(rows[1], 'm');
    press(rows[1], 'Delete');
    expect(calls).toEqual(['into L1 t1', 'done t1 true', 'say Pay rent: done', 'star t1 true', 'say Pay rent: important', 'details L1 t1', 'menu t1', 'delete t1']);
  });

  it('does not tick a task with open subtasks or one you may not work on, and does not edit what you may only read', () => {
    const rows = page();
    can.open = true;
    press(rows[1], 'x');
    can.open = false;
    can.work = false;
    press(rows[1], 'x');
    can.edit = false;
    press(rows[1], 's');
    press(rows[1], 'Delete');
    press(rows[1], 'm'); // read-only: the details instead of the menu
    expect(calls).toEqual(['details L1 t1']);
  });

  it('leaves alone keys that mean nothing here, rows it does not know, and everything while picking tasks', () => {
    const rows = page();
    press(rows[1], 'ArrowLeft'); // up a level means nothing on a page of many lists
    press(rows[1], 'ArrowUp', { shiftKey: true }); // reordering neither
    press(rows[0], 'x'); // t0 is not a task the engine knows
    (app as { selecting: boolean }).selecting = true;
    press(rows[1], 'x');
    onViewKey(new KeyboardEvent('keydown', { key: 'x' })); // from nowhere
    expect(calls).toEqual([]);
  });
});
