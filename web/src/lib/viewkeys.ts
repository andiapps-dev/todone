// The list's row keys (see rowkeys.ts) on pages that show tasks from many lists. What needs one list on screen
// (going up a level, reordering) means nothing here.
import { tick } from 'svelte';
import { app } from '../app.svelte';
import { rowKeyAction } from './rowkeys';

const rows = (): HTMLElement[] => [...document.querySelectorAll<HTMLElement>('ul.tasks > li.task[data-id]')].filter((r) => !r.closest('details:not([open])'));
const main = (row: Element | undefined): HTMLElement | null => row?.querySelector<HTMLElement>('.task-main') ?? null;

export function onViewKey(ev: KeyboardEvent): void {
  const row = (ev.target as Element | null)?.closest<HTMLElement>('li.task');
  const id = row?.dataset.id;
  if (!row || !id || app.selecting) return;
  const act = rowKeyAction(ev);
  if (!act || act.kind === 'up' || act.kind === 'reorder') return;
  const e = app.engine!;
  const t = e.task(id);
  if (!t) return;
  const all = rows();
  const at = all.indexOf(row);
  ev.preventDefault();
  const focus = (i: number): void => void tick().then(() => main(rows()[Math.max(0, Math.min(rows().length - 1, i))])?.focus());
  switch (act.kind) {
    case 'move':
      focus(act.to === 'next' ? at + 1 : act.to === 'prev' ? at - 1 : act.to === 'first' ? 0 : all.length - 1);
      break;
    case 'into':
      app.zoomInto(t.listId, id);
      break;
    case 'tick':
      if (!e.canWork(t.listId) || (!t.completed && e.tasks(t.listId, id).length > 0)) break; // open subtasks: a ring, nothing to tick
      app.toggleDone(id, !t.completed);
      app.announce(`${t.title}: ${t.completed ? 'not done' : 'done'}`);
      focus(at);
      break;
    case 'star':
      if (!e.canEdit(t.listId)) break;
      app.run(() => e.setImportant(id, !t.important));
      app.announce(`${t.title}: ${t.important ? 'not important' : 'important'}`);
      break;
    case 'details':
      app.openDetailsFromView(t.listId, id);
      break;
    case 'menu':
      if (e.canEdit(t.listId)) app.openActions(id);
      else app.openDetailsFromView(t.listId, id);
      break;
    case 'delete':
      if (!e.canEdit(t.listId)) break;
      app.deleteTask(id);
      focus(at);
      break;
  }
}
