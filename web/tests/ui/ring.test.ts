// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

/** Party (Day of, Before, with Day of > Pies, Napkins), and Other, a plain task. */
async function plan() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Plans');
  const add = (title: string, parent: string | null = null) => e.addTask(list, title, { parent })!;
  const party = add('Party');
  const dayOf = add('Day of', party);
  const pies = add('Pies', dayOf);
  const napkins = add('Napkins', dayOf);
  const before = add('Before', party);
  const other = add('Other');
  await ui.go(`#/l/${list}`);
  return { e, list, party, dayOf, pies, napkins, before, other };
}
const row = (title: string) => ui.$$('li.task').find((li) => li.querySelector(':scope > .task-line .title')?.textContent?.trim() === title) as HTMLElement;
const line = (title: string) => row(title).querySelector(':scope > .task-line')!;
const ringBtn = (title: string) => line(title).querySelector<HTMLButtonElement>('.ring-btn');
const box = (title: string) => line(title).querySelector<HTMLInputElement>('input.check');

describe('the ring on a task with subtasks still to do', () => {
  it('stands where the checkbox would, and only on those tasks', async () => {
    await plan();
    expect(ringBtn('Party')).not.toBeNull();
    expect(box('Party')).toBeNull(); // nothing to tick by accident
    expect(box('Other')).not.toBeNull(); // a plain task keeps its checkbox
    expect(ringBtn('Other')).toBeNull();
  });

  it('shows how much of everything under it is done, as a count and as an arc', async () => {
    const t = await plan();
    const r = () => line('Party').querySelector<HTMLElement>('.ring')!;
    expect(r().textContent!.trim()).toBe('0/4');
    expect(r().dataset.done).toBe('0');
    expect(r().dataset.total).toBe('4');
    const arc = () => Number(line('Party').querySelector('.ring-arc')!.getAttribute('stroke-dashoffset'));
    const full = Number(line('Party').querySelector('.ring-arc')!.getAttribute('stroke-dasharray'));
    expect(arc()).toBeCloseTo(full, 3); // nothing done: the whole arc is hidden
    t.e.setCompleted(t.pies, true);
    t.e.setCompleted(t.before, true);
    await ui.settle();
    expect(r().textContent!.trim()).toBe('2/4');
    expect(arc()).toBeCloseTo(full / 2, 3); // half done: half the arc
  });

  it('is tapped to go into the task, and ticks nothing', async () => {
    const t = await plan();
    await ui.click(ringBtn('Party'));
    expect(location.hash).toBe(`#/l/${t.list}/z/${t.party}`);
    expect(ui.app.engine!.descendants(t.party).every((d) => !d.completed)).toBe(true);
    expect(ui.app.engine!.task(t.party)!.completed).toBe(false);
    expect(ui.$('.toast')).toBeNull();
  });

  it('does not stand in the way of the row: it is hidden from screen readers, which hear the row instead', async () => {
    await plan();
    expect(ringBtn('Party')!.getAttribute('aria-hidden')).toBe('true');
    expect(ringBtn('Party')!.tabIndex).toBe(-1);
    expect(line('Party').querySelector('.task-main')!.getAttribute('aria-label')).toBe('Go into “Party”, 2 subtasks, 0 of 4 done');
  });

  it('goes into the task for someone who can only view the list, too', async () => {
    ui = await boot({ user: { id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbb01', username: 'sam', displayName: 'Sam' } });
    const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1';
    const LIST = '11111111-1111-4111-8111-1111111111f7';
    const PARENT = '22222222-2222-4222-8222-222222222201';
    const CHILD = '22222222-2222-4222-8222-222222222202';
    const stamp = '0000000000001-0000-srv';
    const f = (o: Record<string, unknown>) => Object.fromEntries(Object.entries(o).map(([k, v]) => [k, { value: v, stamp, by: OLGA }]));
    const task = (id: string, title: string, parent: string | null, pos: string) => ({ type: 'task', id, listId: LIST, rev: 2, fields: f({ list_id: LIST, parent_id: parent, title, position: pos }) });
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: LIST, owner: { userId: OLGA, username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 2, members: [] }],
        entities: [{ type: 'list', id: LIST, listId: LIST, fields: f({ name: 'Family' }), rev: 1 }, task(PARENT, 'Trip', null, 'V1'), task(CHILD, 'Pack', PARENT, 'V1')],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${LIST}`);
    expect(ui.app.engine!.canEdit(LIST)).toBe(false);
    expect(ringBtn('Trip')).not.toBeNull(); // the ring is there for them too
    await ui.click(ringBtn('Trip'));
    expect(location.hash).toBe(`#/l/${LIST}/z/${PARENT}`); // and takes them in
  });

  it('keeps the title lined up with a plain task\'s, and the row tall enough for it', () => {
    // jsdom does no layout, so check the rules: the ring is larger than the box but takes the same room beside it.
    const css = readFileSync('src/app.css', 'utf8');
    const btn = /\.ring-btn\s*\{([^}]*)\}/.exec(css)![1];
    expect(btn).toMatch(/width:\s*36px/);
    expect(btn).toMatch(/margin:\s*0 -5px/); // 36 - 2*5 = the 26px of a checkbox
    expect(css).toMatch(/\.check\s*\{[^}]*width:\s*26px/);
  });
});

describe('a task that is done, or being picked', () => {
  it('is an ordinary checked box again once it is done, so a tap reopens it', async () => {
    const t = await plan();
    t.e.setCompleted(t.party, true);
    for (const d of t.e.descendants(t.party)) t.e.setCompleted(d.id, true);
    await ui.settle();
    expect(ringBtn('Party')).toBeNull();
    expect(box('Party')!.checked).toBe(true);
    await ui.click(box('Party'));
    expect(ui.app.engine!.task(t.party)!.completed).toBe(false);
    expect(ui.app.engine!.descendants(t.party).every((d) => !d.completed)).toBe(true); // unticking opens what is under it
    expect(ringBtn('Party')).not.toBeNull(); // and it is a ring again
  });

  it('comes back as a ring when a subtask is reopened under a finished task', async () => {
    const t = await plan();
    t.e.setCompleted(t.party, true);
    await ui.settle();
    t.e.setCompleted(t.party, false);
    await ui.settle();
    expect(ringBtn('Party')).not.toBeNull();
  });

  it('gives way to the selection box while picking several, and back to the ring after', async () => {
    const t = await plan();
    ui.app.startSelect(t.other);
    await ui.settle();
    expect(ringBtn('Party')).toBeNull();
    expect(box('Party')!.classList.contains('select')).toBe(true);
    ui.app.endSelect();
    await ui.settle();
    expect(ringBtn('Party')).not.toBeNull();
  });

  it('can still be finished on purpose: ⋯ then Mark done, which says what else it finished', async () => {
    const t = await plan();
    await ui.click(line('Party').querySelector('.row-more'));
    await ui.clickText('.action-list button', 'Mark done');
    expect(ui.app.engine!.task(t.party)!.completed).toBe(true);
    expect(ui.$('.toast')!.textContent).toContain('4 subtasks also done');
  });

  it('finishes by itself when the last subtask is, and then it is a checked box in the Done group', async () => {
    const t = await plan();
    const today = ui.app.today();
    for (const id of [t.pies, t.napkins, t.before]) t.e.complete(id, true, today); // the last of them finishes Day of, then Party
    await ui.settle();
    expect(t.e.task(t.dayOf)!.completed).toBe(true);
    expect(t.e.task(t.party)!.completed).toBe(true);
    expect(ringBtn('Party')).toBeNull();
    expect(box('Party')!.checked).toBe(true);
  });
});

describe('the right-hand side of a row lines up from row to row', () => {
  /** What ends each row: a star (or the empty space where it would be), then a › (or the empty space where none may be added). */
  const ends = (title: string) => {
    const kids = [...line(title).children];
    return kids.slice(-2).map((c) => (c.classList.contains('star-btn') ? 'star' : c.classList.contains('star-gap') ? 'star-gap' : c.classList.contains('zoom-go') ? 'go' : c.classList.contains('zoom-gap') ? 'go-gap' : c.className));
  };

  it('has a star slot and a › slot on every row, in that order, whatever the row is', async () => {
    const t = await plan();
    t.e.setCompleted(t.other, true); // a done task: no star to show, but its place is kept
    t.e.setCompleted(t.before, true);
    await ui.settle();
    expect(ends('Party')).toEqual(['star', 'go']); // an open task with subtasks
    expect(ends('Other')).toEqual(['star-gap', 'go']); // a done plain task
  });

  it('keeps a task that has subtasks and is done the same shape as one that is open', async () => {
    const t = await plan();
    for (const id of [t.pies, t.napkins, t.dayOf, t.before]) t.e.complete(id, true, ui.app.today());
    await ui.settle();
    expect(box('Party')!.checked).toBe(true); // finished, so a box again
    expect(ends('Party')).toEqual(['star-gap', 'go']); // the › stays in its column, only the star's place is empty
    expect(line('Party').querySelector('.chips')).toBeNull(); // and there is no second line to make it taller
  });

  it('shows a plain open task with its star in the same slot', async () => {
    await plan();
    expect(ends('Other')).toEqual(['star', 'go']);
  });

  it('gives a task someone starred a star even when it is done', async () => {
    const t = await plan();
    t.e.setImportant(t.other, true);
    t.e.setCompleted(t.other, true);
    await ui.settle();
    expect(ends('Other')).toEqual(['star', 'go']);
  });
});
