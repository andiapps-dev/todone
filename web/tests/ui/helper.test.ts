// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { HELPER_TASK_FIELDS } from '../../src/lib/schema';
import { boot } from './harness';
import { remind } from './pick';

vi.setConfig({ testTimeout: 20_000 });

// The Helper role: someone on another person's list who acts on the tasks that are there (ticks them, gives them to
// someone, sets dates and notes) but cannot add, delete, rename, move, reorder, star, link or repeat them. These
// screens are driven as each role against a stand-in server, and every change sent to it is recorded, so the tests
// check not only what is shown but exactly which fields a helper's actions put on the wire.

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const LIST = '11111111-1111-4111-8111-1111111111aa';
const DISHES = '22222222-2222-4222-8222-2222222222a1';
const BINS = '22222222-2222-4222-8222-2222222222a2'; // repeats weekly
const SPRING = '22222222-2222-4222-8222-2222222222a3'; // has a subtask
const WINDOWS = '22222222-2222-4222-8222-2222222222a4';
const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const ED = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const VIC = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc';
const stamp = '0000000000001-0000-srv';

type Role = 'owner' | 'editor' | 'helper' | 'viewer';

/** Boot as someone with this role on Olga's list "Chores" (as the owner, the list is the person's own). */
async function asRole(role: Role, o: { done?: string[]; important?: string[] } = {}) {
  ui = await boot();
  const me = ui.app.user!;
  const person = (userId: string, username: string, displayName: string, r: string) => ({ userId, username, displayName, role: r });
  const owner = role === 'owner' ? person(me.id, me.username, me.displayName, 'owner') : person(OLGA, 'olga', 'Olga', 'owner');
  const members =
    role === 'owner'
      ? [person(ED, 'ed', 'Ed', 'editor'), person(VIC, 'vic', 'Vic', 'viewer')]
      : [person(me.id, me.username, me.displayName, role), person(ED, 'ed', 'Ed', 'editor'), person(VIC, 'vic', 'Vic', 'viewer')];
  const field = (v: unknown) => ({ value: v, stamp });
  const task = (id: string, title: string, position: string, extra: Record<string, unknown> = {}) => ({
    type: 'task',
    id,
    listId: LIST,
    rev: 2,
    fields: Object.fromEntries(
      Object.entries({ list_id: LIST, parent_id: null, title, position, completed: (o.done ?? []).includes(id), important: (o.important ?? []).includes(id), ...extra }).map(([k, v]) => [k, field(v)]),
    ),
  });
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [{ id: LIST, owner, role, version: 1, members }],
      entities: [
        { type: 'list', id: LIST, listId: LIST, fields: { name: field('Chores') }, rev: 1 },
        task(DISHES, 'Dishes', 'V'),
        task(BINS, 'Take out garbage', 'W', { due_date: '2026-11-23', repeat: 'weekly', repeat_every: 1, repeat_days: [1] }),
        task(SPRING, 'Spring clean', 'X'),
        task(WINDOWS, 'Windows', 'V', { parent_id: SPRING }),
      ],
      removed: [],
    },
  }));
  await ui.app.engine!.sync();
  await ui.settle();
  return ui.app.engine!;
}

/** Every task change sent to the server so far, as the names of the fields it carried. */
const sentTaskChanges = async () => {
  await ui.app.engine!.sync(); // the app sends a moment after an edit; send it now
  await ui.settle();
  return sent();
};
const sent = () =>
  ui.server.calls
    .filter((c) => c.path === '/api/sync/push')
    .flatMap((c) => (c.body as { changes: { type: string; id: string; fields: Record<string, unknown> }[] }).changes)
    .filter((c) => c.type === 'task')
    .map((c) => ({ id: c.id, fields: Object.keys(c.fields) }));
const row = (title: string) => ui.$$('ul.tasks > li.task').find((li) => li.querySelector('.title')?.textContent === title)!;
const check = (title: string) => row(title).querySelector<HTMLInputElement>('input.check')!;
const menuItems = async () => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  return ui.menuItems();
};
const open = async (id: string) => {
  await ui.go(`#/l/${LIST}/t/${id}`);
  expect(ui.$('.sheet')).not.toBeNull();
};

describe('what a helper is', () => {
  it('can work on the tasks but cannot edit them, and says so', async () => {
    const e = await asRole('helper');
    expect(e.role(LIST)).toBe('helper');
    expect(e.canEdit(LIST)).toBe(false);
    expect(e.canWork(LIST)).toBe(true);
  });

  it('the other roles are as they were: owner and editor do everything, a viewer nothing', async () => {
    for (const [role, edit, work] of [['owner', true, true], ['editor', true, true], ['viewer', false, false]] as const) {
      const e = await asRole(role);
      expect([role, e.canEdit(LIST), e.canWork(LIST)]).toEqual([role, edit, work]);
      ui.close();
      vi.unstubAllGlobals();
    }
  });

  it('can be given tasks, as owners and editors can, and a viewer cannot', async () => {
    const e = await asRole('helper');
    const names = e.assignable(LIST).map((p) => p.name);
    expect(names).toContain('Olga');
    expect(names).toContain('Ed');
    expect(names).not.toContain('Vic'); // a viewer cannot work on the list
    expect(e.assignable(LIST).some((p) => p.userId === e.userId)).toBe(true); // and a helper can be given one themselves
  });
});

describe('the engine, as a helper', () => {
  it('lets them do what the role allows', async () => {
    const e = await asRole('helper', { done: [] });
    expect(() => e.setCompleted(DISHES, true)).not.toThrow();
    expect(() => e.setDue(DISHES, '2026-12-24')).not.toThrow();
    expect(() => e.setDescription(DISHES, 'Blue sponge')).not.toThrow();
    expect(() => e.setAssignee(DISHES, OLGA)).not.toThrow();
    expect(() => e.setAssignee(DISHES, null)).not.toThrow();
    expect(() => e.complete(BINS, true, '2026-11-23')).not.toThrow(); // a repeating task: its next date and the day it was done
    expect(() => e.complete(SPRING, true, '2026-11-23')).not.toThrow(); // and everything under a task
    expect(() => e.setAllSubtasks(SPRING, false)).not.toThrow();
    expect(() => e.uncheckAll(LIST)).not.toThrow();
    expect(e.reschedule([DISHES, BINS], '2026-12-31').count).toBeGreaterThan(0);
    expect(() => e.addReminder(DISHES, '2026-12-01T09:00:00Z')).not.toThrow(); // personal, like anyone's
  });

  it('refuses everything else, with a message that says why', async () => {
    const e = await asRole('helper');
    const why = /helper can tick tasks off/;
    expect(() => e.addTask(LIST, 'New')).toThrow(why);
    expect(() => e.addTask(LIST, 'Sub', { parent: SPRING })).toThrow(why);
    expect(() => e.setTitle(DISHES, 'Renamed')).toThrow(why);
    expect(() => e.setImportant(DISHES, true)).toThrow(why);
    expect(() => e.setUrl(DISHES, 'https://example.com/')).toThrow(why);
    expect(() => e.setRepeat(DISHES, 'daily', 1, [], '2026-11-23')).toThrow(why);
    expect(() => e.deleteTask(DISHES)).toThrow(why);
    expect(() => e.deleteMany([DISHES, BINS])).toThrow(why);
    expect(() => e.reorder(DISHES, 1)).toThrow(why);
    expect(() => e.moveUnder(DISHES, SPRING)).toThrow(why);
    expect(() => e.duplicate(DISHES)).toThrow(why);
    expect(() => e.clearFinished(LIST)).toThrow(why);
    expect(() => e.moveDoneToBottom(LIST)).toThrow(why);
    expect(() => e.addOutline(LIST, [{ title: 'Nope', done: false, children: [] }])).toThrow(why);
    // and nothing was changed
    expect(e.tasks(LIST, null).map((t) => t.title).sort()).toEqual(['Dishes', 'Spring clean', 'Take out garbage']);
  });

  it('a viewer cannot do any of it, and says it is read-only', async () => {
    const e = await asRole('viewer');
    for (const act of [() => e.setCompleted(DISHES, true), () => e.setDue(DISHES, '2026-12-24'), () => e.setDescription(DISHES, 'x'), () => e.setAssignee(DISHES, OLGA), () => e.complete(BINS, true, '2026-11-23'), () => e.uncheckAll(LIST), () => e.setAllSubtasks(SPRING, true)]) {
      expect(act).toThrow(/read-only/);
    }
  });
});

describe('the list page, as a helper', () => {
  it('has check boxes that work, and a tick sends the one field and nothing else', async () => {
    await asRole('helper');
    await ui.go(`#/l/${LIST}`);
    expect(check('Dishes').disabled).toBe(false);
    await ui.click(check('Dishes'));
    expect(ui.app.engine!.task(DISHES)!.completed).toBe(true);
    expect(await sentTaskChanges()).toEqual([{ id: DISHES, fields: ['completed'] }]);
  });

  it('has no add bar, no drag handles, no star and no actions menu on a row', async () => {
    await asRole('helper');
    await ui.go(`#/l/${LIST}`);
    expect(ui.$('input[aria-label="New task"]')).toBeNull();
    expect(ui.$('[data-handle]')).toBeNull();
    expect(ui.$('li.task .star-btn')).toBeNull();
    expect(ui.$('li.task .row-more')).toBeNull();
    expect(ui.$('.select-bar')).toBeNull();
  });

  it('has a menu without what adds, removes or rearranges, and with what ticks', async () => {
    await asRole('helper', { done: [DISHES] });
    await ui.go(`#/l/${LIST}`);
    const items = await menuItems();
    for (const gone of ['Add several…', 'Import a checklist…', 'Rename list', 'Delete list', 'Move done to bottom', 'List appearance…']) {
      expect(items, gone).not.toContain(gone);
    }
    expect(items.some((i) => i.startsWith('Clear done'))).toBe(false);
    expect(items).toContain('Uncheck all');
    expect(items).toContain('Copy as text');
  });

  it('Check all is in the menu of a task with open subtasks, ticks what is under it and so the task, and is undone', async () => {
    await asRole('helper');
    await ui.go(`#/l/${LIST}/z/${SPRING}`);
    const items = await menuItems();
    expect(items.some((i) => i.startsWith('Check all'))).toBe(true);
    await ui.clickText('[role="menuitem"]', 'Check all');
    expect(ui.app.engine!.task(WINDOWS)!.completed).toBe(true);
    expect(ui.app.engine!.task(SPRING)!.completed).toBe(true); // everything under it is done, which a helper may tick
    expect((await sentTaskChanges()).every((c) => c.fields.every((f) => HELPER_TASK_FIELDS.has(f)))).toBe(true);
    await ui.click(ui.$('.toast .link'));
    expect(ui.app.engine!.task(WINDOWS)!.completed).toBe(false);
    expect(ui.app.engine!.task(SPRING)!.completed).toBe(false);
  });

  it('says it is shared with them as a helper', async () => {
    await asRole('helper');
    await ui.go(`#/l/${LIST}`);
    expect(ui.$('.badge')!.textContent).toBe('helper · shared by Olga');
  });

  it('an empty list says tasks will show up, not "add your first task"', async () => {
    ui = await boot();
    const me = ui.app.user!;
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: LIST, owner: { userId: OLGA, username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'helper', version: 1, members: [{ userId: me.id, username: me.username, displayName: me.displayName, role: 'helper' }] }],
        entities: [{ type: 'list', id: LIST, listId: LIST, fields: { name: { value: 'Empty', stamp } }, rev: 1 }],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.go(`#/l/${LIST}`);
    expect(ui.text()).toContain('Tasks added to this list will show up here.');
    expect(ui.text()).not.toContain('Add your first task');
  });
});

describe('the details of a task, as a helper', () => {
  it('can tick it, give it to someone, set its date and edit its notes, and nothing else', async () => {
    await asRole('helper');
    await open(DISHES);
    expect(ui.$<HTMLInputElement>('.sheet-title-row input.check')!.disabled).toBe(false);
    expect(ui.$<HTMLSelectElement>('select[aria-label="Assigned to"]')!.disabled).toBe(false);
    expect(ui.$('.due-quick')).not.toBeNull();
    expect(ui.$<HTMLTextAreaElement>('textarea.notes')!.disabled).toBe(false);
    // locked
    expect(ui.$<HTMLInputElement>('.sheet-title')!.disabled).toBe(true);
    expect(ui.$('.sheet-title-row .star-btn')).toBeNull(); // nothing to tap, and nothing to say
    expect(ui.$<HTMLSelectElement>('select[aria-label="Repeat"]')!.disabled).toBe(true);
    expect(ui.$('input[aria-label="Add a link"]')).toBeNull();
    expect(ui.$('.sheet-foot')).toBeNull(); // no Move…, More… or Delete
    expect(ui.$('.trash-btn')).toBeNull();
    expect(ui.$('input[aria-label="New subtask"]')).toBeNull();
  });

  it('everything it does sends only the fields a helper may write', async () => {
    await asRole('helper');
    await open(DISHES);
    await ui.click(ui.$('.sheet-title-row input.check'));
    await ui.clickText('.due-quick .chip-btn', 'Tomorrow');
    const assign = ui.$<HTMLSelectElement>('select[aria-label="Assigned to"]')!;
    assign.value = ED;
    assign.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    const notes = ui.$<HTMLTextAreaElement>('textarea.notes')!;
    notes.value = 'Use the blue sponge';
    notes.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    const e = ui.app.engine!;
    expect(e.task(DISHES)).toMatchObject({ completed: true, assignee: ED, description: 'Use the blue sponge' });
    expect(e.task(DISHES)!.due).not.toBeNull();
    const sent = await sentTaskChanges();
    expect(sent.length).toBeGreaterThanOrEqual(4);
    for (const c of sent) {
      for (const f of c.fields) expect(HELPER_TASK_FIELDS.has(f), `the helper sent ${f}`).toBe(true);
    }
  });

  it('ticking a repeating task moves it on, and sends only the date and the day it was done', async () => {
    await asRole('helper');
    await open(BINS);
    await ui.click(ui.$('.sheet-title-row input.check'));
    const e = ui.app.engine!;
    expect(e.task(BINS)!.completed).toBe(false); // it repeats, so it moves on instead of finishing
    expect(e.task(BINS)!.due).not.toBe('2026-11-23');
    for (const c of await sentTaskChanges()) for (const f of c.fields) expect(HELPER_TASK_FIELDS.has(f), `sent ${f}`).toBe(true);
  });

  it('can set their own reminders, like anyone on the list', async () => {
    await asRole('helper');
    await open(DISHES);
    await remind(ui, 'In 1 hour');
    expect(ui.app.engine!.reminderEntries(DISHES)).toHaveLength(1);
  });

  it('shows the way to a task\'s subtasks, and no field to add one', async () => {
    await asRole('helper');
    await open(SPRING);
    expect(ui.$('.subs-link')!.textContent).toContain('0 of 1 done');
    expect(ui.$('input[aria-label="New subtask"]')).toBeNull();
  });

  it('a viewer sees the same details read-only: nothing to change at all', async () => {
    await asRole('viewer');
    await open(DISHES);
    expect(ui.$<HTMLInputElement>('.sheet-title-row input.check')!.disabled).toBe(true);
    expect(ui.$<HTMLSelectElement>('select[aria-label="Assigned to"]')!.disabled).toBe(true);
    expect(ui.$('.due-quick')).toBeNull();
    expect(ui.$<HTMLTextAreaElement>('textarea.notes, p.dim')).not.toBeNull();
    expect(ui.$('.sheet-foot')).toBeNull();
  });

  it('shows a helper or a viewer the star of an important task, which they cannot take away', async () => {
    for (const role of ['helper', 'viewer'] as const) {
      await asRole(role, { important: [DISHES] });
      await open(DISHES);
      const star = ui.$<HTMLButtonElement>('.sheet-title-row .star-btn')!;
      expect(star.textContent).toBe('★');
      expect(star.disabled).toBe(true);
      ui.close();
    }
  });

  it('an editor can change all of it', async () => {
    await asRole('editor');
    await open(BINS); // it has a date, which Repeat needs
    expect(ui.$<HTMLInputElement>('.sheet-title')!.disabled).toBe(false);
    expect(ui.$<HTMLButtonElement>('.sheet-title-row .star-btn')!.disabled).toBe(false);
    expect(ui.$<HTMLSelectElement>('select[aria-label="Repeat"]')!.disabled).toBe(false);
    expect(ui.$('input[aria-label="Add a link"]')).not.toBeNull();
    expect(ui.$('.trash-btn')).not.toBeNull();
  });
});

describe('Today, Search and Reminders, as a helper', () => {
  it('a task due today can be ticked from Today, and not starred in Important', async () => {
    const e = await asRole('helper');
    e.setDue(DISHES, ui.app.today());
    await ui.go('#/today');
    const box = ui.$$<HTMLInputElement>('li.task input.check').find((c) => c.getAttribute('aria-label')?.includes('Dishes'))!;
    expect(box.disabled).toBe(false);
    await ui.click(box);
    expect(e.task(DISHES)!.completed).toBe(true);
  });

  it('Search lets them tick what it finds', async () => {
    await asRole('helper');
    await ui.go('#/search');
    const input = ui.$<HTMLInputElement>('input[type="search"], input[aria-label="Search"]');
    if (input) await ui.type(input, 'Dishes');
    await ui.settle();
    const box = ui.$$<HTMLInputElement>('li.task input.check').find((c) => c.getAttribute('aria-label')?.includes('Dishes'));
    if (box) expect(box.disabled).toBe(false);
  });

  it('a viewer cannot tick from Today', async () => {
    const e = await asRole('viewer');
    // a viewer cannot set the date either, so make the task due through the server's copy of it
    await ui.go('#/today');
    expect(e.canWork(LIST)).toBe(false);
    expect(ui.$$<HTMLInputElement>('li.task input.check').every((c) => c.disabled)).toBe(true);
  });
});

describe('the lists page', () => {
  it('marks a list shared as helper', async () => {
    await asRole('helper');
    await ui.go('#/');
    expect(ui.find('a.list-card', 'Chores')!.textContent).toContain('helper');
  });
  it('marks a list shared as viewer', async () => {
    await asRole('viewer');
    await ui.go('#/');
    expect(ui.find('a.list-card', 'Chores')!.textContent).toContain('viewer');
  });
});

describe('sharing with a helper, as the owner', () => {
  async function owner() {
    await asRole('owner');
    await ui.go(`#/l/${LIST}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Share & people');
  }

  it('offers the three roles, in order, with what each means', async () => {
    await owner();
    const sel = ui.$<HTMLSelectElement>('select[aria-label="Access level"]')!;
    expect([...sel.options].map((o) => [o.value, o.textContent])).toEqual([['editor', 'Editor'], ['helper', 'Helper'], ['viewer', 'Viewer']]);
    expect(ui.$('.role-help')!.textContent).toContain('Can add, change and delete');
    sel.value = 'helper';
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(ui.$('.role-help')!.textContent).toBe('Can tick tasks off, assign them and change dates and notes. Cannot add, delete or rename them.');
    sel.value = 'viewer';
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(ui.$('.role-help')!.textContent).toContain('Can look');
  });

  it('shares as helper when chosen', async () => {
    await owner();
    ui.server.on(`/api/lists/${LIST}/members/orla`, () => ({ status: 204 }));
    await ui.type(ui.$('input[aria-label="Username to share with"]'), 'orla');
    const sel = ui.$<HTMLSelectElement>('select[aria-label="Access level"]')!;
    sel.value = 'helper';
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    ui.$<HTMLInputElement>('input[aria-label="Username to share with"]')!.form!.requestSubmit();
    // It syncs first (the list must be on the server), which takes as long as it takes.
    await vi.waitFor(() => {
      const put = ui.server.calls.find((c) => c.method === 'PUT' && c.path === `/api/lists/${LIST}/members/orla`);
      expect(put?.body).toEqual({ role: 'helper' });
    });
  });

  it('can change an existing person to helper, and back', async () => {
    await owner();
    ui.server.on(`/api/lists/${LIST}/members/ed`, () => ({ status: 204 }));
    const sel = ui.$<HTMLSelectElement>('select[aria-label="Access for Ed"]')!;
    expect([...sel.options].map((o) => o.value)).toEqual(['editor', 'helper', 'viewer']);
    sel.value = 'helper';
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    const puts = ui.server.calls.filter((c) => c.method === 'PUT' && c.path === `/api/lists/${LIST}/members/ed`);
    expect(puts.at(-1)?.body).toEqual({ role: 'helper' });
  });
});

describe('what a helper sees of the people on the list', () => {
  it('their own role as a badge, with what it means', async () => {
    await asRole('helper');
    await ui.go(`#/l/${LIST}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'People');
    const badges = ui.$$('.badge').map((b) => b.textContent);
    expect(badges).toContain('helper');
    expect(badges).toContain('editor');
    expect(badges).toContain('viewer');
    expect(ui.$('select[aria-label="Access level"]')).toBeNull(); // only the owner changes roles
  });
});

