// @vitest-environment jsdom
// Making a reminder for the person a task is given to: the choice in the popup, what the task's details say about each
// reminder, and what is shown of one somebody else made for me. The data side is in tests/remindfor.test.ts.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';
import { dueAt } from '../../src/lib/when';
import { openRemind, remind, setReminderAt, whenItem } from './pick';

vi.setConfig({ testTimeout: 30_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const stamp = '0000000000001-0000-srv';
let n = 0;
let list = '', dishes = '', bins = '', laundry = '';
const ME = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb0';
const OLGA = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1';
const KIM = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2';

/**
 * A list owned by Olga, shared with me and Kim. Dishes is nobody's, Bins is Kim's, Laundry is mine. `role` is mine;
 * `more` adds rows (reminders other people made).
 */
async function shared(role = 'editor', more: (ids: { dishes: string; bins: string; laundry: string }) => Record<string, unknown>[] = () => []) {
  n++;
  const tail = String(n).padStart(2, '0');
  list = `33333333-3333-4333-8333-3333333333${tail}`;
  [dishes, bins, laundry] = [1, 2, 3].map((k) => `44444444-4444-4444-8444-44444444${k}${String(n).padStart(3, '0')}`);
  ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Sam' } });
  const person = (userId: string, name: string, r: string) => ({ userId, username: name.toLowerCase(), displayName: name, role: r });
  const row = (type: string, id: string, f: Record<string, unknown>, by?: string) => ({
    type,
    id,
    listId: list,
    rev: 2,
    fields: Object.fromEntries(Object.entries(f).map(([k, v]) => [k, { value: v, stamp, ...(by ? { by } : {}) }])),
  });
  const task = (id: string, title: string, pos: string, f: Record<string, unknown> = {}) => row('task', id, { list_id: list, parent_id: null, title, position: pos, ...f });
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [{ id: list, owner: person(OLGA, 'Olga', 'owner'), role, version: 1, members: [person(ME, 'Sam', role), person(KIM, 'Kim', 'editor')] }],
      entities: [
        { type: 'list', id: list, listId: list, fields: { name: { value: 'Chores', stamp } }, rev: 1 },
        task(dishes, 'Dishes', 'Va'),
        task(bins, 'Bins', 'Vb', { assignee: KIM }),
        task(laundry, 'Laundry', 'Vc', { assignee: ME }),
        ...more({ dishes, bins, laundry }),
      ],
      removed: [],
    },
  }));
  await ui.app.engine!.sync();
  await ui.settle();
  await ui.go(`#/l/${list}`);
  return { e: ui.app.engine!, row, rowOf: (title: string) => ui.$$('li.task').find((li) => li.textContent!.includes(title))! };
}

const choice = () => ui.$$('.rem-for .seg button');
const label = (b: Element) => b.textContent!.trim();

describe('the choice in the reminder popup', () => {
  it('is offered on a task given to someone else, and goes to them unless Me is chosen', async () => {
    const { e, rowOf } = await shared();
    await ui.openDetails(rowOf('Bins'));
    await openRemind(ui);
    expect(choice().map(label)).toEqual(['Me', 'Kim']);
    expect(choice()[1].getAttribute('aria-pressed')).toBe('true'); // the person it is given to is the default
    expect(ui.$('.rem-for')!.getAttribute('aria-label')).toBe('Who is reminded');

    await ui.click(whenItem(ui, 'Tomorrow morning'));
    expect(e.reminderEntriesShown(bins)).toHaveLength(1);
    expect(e.reminderEntriesShown(bins)[0]).toMatchObject({ forUser: KIM, mine: false });
    expect(ui.$('.toast')!.textContent).toContain('Reminder set for Kim');
    expect(ui.$('.rem-row .tag.who')!.textContent).toContain('→ Kim'); // and the details say where it goes
    expect(e.reminderCount(bins)).toBe(0); // not counted as mine
  });

  it('tags a reminder the same way however it got to be mine: only when the task is somebody else\'s', async () => {
    const { e, rowOf } = await shared();
    const tag = () => ui.$$('.rem-row').map((r) => r.querySelector('.tag.who')?.textContent?.trim() ?? '-').sort().join(',');
    await ui.openDetails(rowOf('Bins'));
    await openRemind(ui);
    await ui.click(choice()[0]); // an ordinary reminder of mine, on Kim's task
    await ui.click(whenItem(ui, 'Tomorrow morning'));
    await remind(ui, 'Tomorrow morning'); // and one made for Kim
    expect(tag()).toBe('Only you,→ Kim');
    e.setAssignee(bins, ME);
    await ui.settle();
    expect(tag()).toBe('-,-'); // the task is mine: every reminder is, however it got that way, so nothing to say
    e.setAssignee(bins, null);
    await ui.settle();
    expect(tag()).toBe('-,-'); // nobody has it: the same
    e.setAssignee(bins, KIM);
    await ui.settle();
    expect(tag()).toBe('Only you,→ Kim'); // and Kim's again
    e.setAssignee(bins, OLGA);
    await ui.settle();
    expect(tag()).toBe('Only you,→ Olga'); // to a third person: hers at once, with no moment of "only you" before the server says so
  });

  it('goes with the task when made while nobody has it, or I do: given to someone, it is theirs at once', async () => {
    const { e, rowOf } = await shared();
    const tag = () => ui.$$('.rem-row').map((r) => r.querySelector('.tag.who')?.textContent?.trim() ?? '-').join(',');
    await ui.openDetails(rowOf('Dishes')); // nobody's: no one is asked whom it is for
    await openRemind(ui);
    expect(choice()).toHaveLength(0);
    await ui.click(whenItem(ui, 'Tomorrow morning'));
    expect(e.reminderEntries(dishes)[0]).toMatchObject({ forUser: ME, fromUser: null, mine: true }); // recorded as "whoever has it"
    expect(tag()).toBe('-');
    e.setAssignee(dishes, KIM);
    await ui.settle();
    expect(tag()).toBe('→ Kim'); // it went with the task, with no wait for the server
    expect(e.reminderEntries(dishes)).toEqual([]);
    e.setAssignee(dishes, OLGA);
    await ui.settle();
    expect(tag()).toBe('→ Olga'); // and keeps going with it
    e.setAssignee(dishes, ME);
    await ui.settle();
    expect(tag()).toBe('-'); // back to me: nothing to say
    expect(e.reminderEntries(dishes)).toHaveLength(1);
  });

  it('is pinned to me when I choose Me on someone else\'s task, and then stays mine whoever has the task', async () => {
    const { e, rowOf } = await shared();
    const tag = () => ui.$$('.rem-row').map((r) => r.querySelector('.tag.who')?.textContent?.trim() ?? '-').join(',');
    await ui.openDetails(rowOf('Bins'));
    await openRemind(ui);
    await ui.click(choice()[0]);
    await ui.click(whenItem(ui, 'Tomorrow morning'));
    expect(e.reminderEntries(bins)[0]).toMatchObject({ forUser: null });
    e.setAssignee(bins, OLGA);
    await ui.settle();
    expect(tag()).toBe('Only you');
    e.setAssignee(bins, ME);
    e.setAssignee(bins, KIM);
    await ui.settle();
    expect(e.reminderEntries(bins)[0]).toMatchObject({ forUser: null, mine: true });
  });

  it('makes an ordinary reminder, marked "Only you", when Me is chosen', async () => {
    const { e, rowOf } = await shared();
    await ui.openDetails(rowOf('Bins'));
    await openRemind(ui);
    await ui.click(choice()[0]);
    expect(choice()[0].getAttribute('aria-pressed')).toBe('true');
    await ui.click(whenItem(ui, 'Tomorrow morning'));
    expect(e.reminderEntries(bins)).toHaveLength(1);
    expect(e.reminderEntries(bins)[0]).toMatchObject({ forUser: null, mine: true });
    expect(ui.$('.toast')!.textContent).not.toContain('for Kim');
    expect(ui.$('.rem-row .tag.who')!.textContent).toContain('Only you');
    // and one for Kim at the same time is a different reminder, not "already set"
    await remind(ui, 'Tomorrow morning');
    expect(e.reminderEntriesShown(bins)).toHaveLength(2);
  });

  it('is not offered on my own task, on nobody\'s, or to someone who can only look', async () => {
    const { rowOf } = await shared();
    await ui.openDetails(rowOf('Laundry'));
    await openRemind(ui);
    expect(ui.$('.rem-for')).toBeNull();
    ui.close();

    await shared();
    await ui.openDetails(rowOf('Dishes'));
    await openRemind(ui);
    expect(ui.$('.rem-for')).toBeNull();
    ui.close();

    const v = await shared('viewer');
    await ui.openDetails(v.rowOf('Bins'));
    await openRemind(ui);
    expect(ui.$('.rem-popup')).not.toBeNull();
    expect(ui.$('.rem-for')).toBeNull();
  });

  it('keeps the choice when the reminder is set from the calendar and for the due day', async () => {
    const { e, rowOf } = await shared();
    e.setDue(bins, '2031-05-04');
    await ui.settle();
    await ui.openDetails(rowOf('Bins'));
    await openRemind(ui);
    await ui.click(whenItem(ui, 'On the due day'));
    await ui.click(ui.$('.rem-popup .rem-set'));
    const only = e.reminderEntriesShown(bins);
    expect(only).toHaveLength(1);
    expect(only[0]).toMatchObject({ forUser: KIM, onDue: expect.any(String) });
  });
});

describe('a reminder somebody else made for me', () => {
  const forMe = (ids: { laundry: string }, id: string, task = ids.laundry) => [
    {
      type: 'reminder',
      id,
      listId: list,
      rev: 3,
      fields: {
        task_id: { value: task, stamp, by: OLGA },
        remind_at: { value: new Date(Date.now() + 7200_000).toISOString(), stamp, by: OLGA },
        for_user: { value: ME, stamp, by: OLGA },
      },
    },
  ];
  const REM = () => `55555555-5555-4555-8555-5555555${String(n + 1).padStart(5, '0')}`;

  it('is mine while the task is mine: listed as "from Olga", on my Reminders, and mine to move or remove', async () => {
    const { e, rowOf } = await shared('editor', (ids) => forMe(ids, REM()));
    expect(e.reminderEntries(laundry)).toHaveLength(1);
    expect(e.reminders().filter((r) => r.task.id === laundry)).toHaveLength(1);
    expect(e.reminders().find((r) => r.task.id === laundry)!.from).toBe('Olga');
    await ui.go('#/reminders/upcoming');
    expect(ui.$('.reminder')!.textContent).toContain('from Olga'); // said on my Reminders screen too
    await ui.go(`#/l/${list}`);
    await ui.openDetails(rowOf('Laundry'));
    expect(ui.$('.rem-row .rem-from')!.textContent).toContain('from Olga');
    await ui.click(ui.$('.rem-row .rem-text'));
    expect(ui.$('.rem-for')).toBeNull(); // it is already for me
    expect(ui.$('.rem-popup [data-fold="repeat"]')).toBeNull(); // and it keeps the way it repeats
    const id = e.reminderEntries(laundry)[0].id;
    await setReminderAt(ui, '2031-05-04', '15:45');
    const [moved] = e.reminderEntries(laundry);
    expect(moved).toMatchObject({ id, at: dueAt('2031-05-04', '15:45'), forUser: ME }); // the same reminder, not a copy of my own
    expect(moved.fromUser).toBe(OLGA);
    expect(ui.$('.toast')!.textContent).toContain('Reminder moved');
    expect(ui.$('.rem-row .rem-from')!.textContent).toContain('from Olga');
    await ui.click(ui.$('.rem-row [aria-label^="Remove the reminder"]'));
    expect(e.reminderEntriesShown(laundry)).toEqual([]);
  });

  it('is not listed once the task is someone else\'s', async () => {
    const { e, rowOf } = await shared('editor', (ids) => forMe(ids, REM(), ids.bins)); // for me, but the task is Kim's
    expect(e.reminderEntries(bins)).toEqual([]);
    expect(e.reminders().filter((r) => r.task.id === bins)).toEqual([]);
    await ui.openDetails(rowOf('Bins'));
    expect(ui.$('.rem-row')).toBeNull();
  });
});
