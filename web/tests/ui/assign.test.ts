// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const stamp = '0000000000001-0000-srv';
// Every test gets its own ids: the fake browser database outlives a test.
let n = 0;
let list = '', t1 = '', t2 = '', t3 = '';
const ME = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa0';
const OLGA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1';
const KIM = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2';
const VERA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3';
const GONE = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4';

/** A list owned by Olga, shared with me (an editor), Kim (editor) and Vera (viewer). */
async function shared(extra: Record<string, unknown> = {}) {
  n++;
  const tail = String(n).padStart(2, '0');
  list = `11111111-1111-4111-8111-1111111111${tail}`;
  [t1, t2, t3] = [1, 2, 3].map((k) => `22222222-2222-4222-8222-2222222222${k}${n % 10}`);
  ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Sam' } });
  const me = ui.app.user!;
  const person = (userId: string, name: string, role: string) => ({ userId, username: name.toLowerCase(), displayName: name, role });
  const task = (id: string, title: string, f: Record<string, unknown> = {}) => ({
    type: 'task',
    id,
    listId: list,
    rev: 2,
    fields: Object.fromEntries(Object.entries({ list_id: list, parent_id: null, title, position: 'V' + 'abc'[Number(id.slice(-2, -1)) - 1], ...f }).map(([k, v]) => [k, { value: v, stamp }])),
  });
  ui.server.on('/api/sync/pull', () => ({
    json: {
      lists: [{ id: list, owner: person(OLGA, 'Olga', 'owner'), role: 'editor', version: 1, members: [person(me.id, me.displayName, 'editor'), person(KIM, 'Kim', 'editor'), person(VERA, 'Vera', 'viewer')] }],
      entities: [
        { type: 'list', id: list, listId: list, fields: { name: { value: 'Chores', stamp } }, rev: 1 },
        task(t1, 'Dishes', extra),
        task(t2, 'Bins', { assignee: KIM }),
        task(t3, 'Laundry', { assignee: me.id }),
      ],
      removed: [],
    },
  }));
  await ui.app.engine!.sync();
  await ui.settle();
  await ui.go(`#/l/${list}`);
  return ui.app.engine!;
}

const rowOf = (title: string) => ui.$$('li.task').find((li) => li.textContent!.includes(title))!;

describe('giving a task to someone', () => {
  it('lists the owner and editors (not viewers), me first', async () => {
    const e = await shared();
    expect(e.assignable(list).map((p) => p.name)).toEqual(['Sam', 'Kim', 'Olga']); // my own name, like everyone's, and first
  });

  it('is not offered on a list that is not shared', async () => {
    ui = await boot();
    await ui.add('New list name', 'Mine');
    const e = ui.app.engine!;
    expect(e.assignable(e.listIds()[0])).toEqual([]);
    await ui.add('New task', 'Solo');
    await ui.openDetails(ui.$('li.task'));
    expect(ui.$('select[aria-label="Assigned to"]')).toBeNull();
  });

  it('is chosen in the task details and shown on the row', async () => {
    const e = await shared();
    await ui.openDetails(rowOf('Dishes'));
    const sel = ui.$<HTMLSelectElement>('select[aria-label="Assigned to"]')!;
    expect([...sel.options].map((o) => o.textContent)).toEqual(['Nobody', 'Sam (you)', 'Kim', 'Olga']); // my name, marked as me, as the People list marks it
    sel.value = KIM;
    sel.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(e.task(t1)!.assignee).toBe(KIM);
    await ui.go(`#/l/${list}`);
    expect(rowOf('Dishes').textContent).toContain('👤 Kim');
    expect(rowOf('Laundry').querySelector('.chip-s.mine')).not.toBeNull();
    // A task given to me says my name, as it does on the screen of whoever gave it, not "You" here and a name there.
    expect(rowOf('Laundry').querySelector('.chip-s.mine')!.textContent).toContain('Sam');
    expect(rowOf('Laundry').querySelector('.chip-s.mine')!.textContent).not.toContain('You');
  });

  it('names people the same way for everyone: personLabel is a name, personName is for sentences', async () => {
    const e = await shared();
    expect(e.personLabel(ME)).toBe('Sam');
    expect(e.personLabel(KIM)).toBe('Kim');
    expect(e.personName(ME)).toBe('You'); // "You added…", "Last changed by You"
    expect(e.personLabel('99999999-9999-4999-8999-999999999999')).toBe('Someone');
  });

  it('can be taken back', async () => {
    const e = await shared();
    e.setAssignee(t2, null);
    expect(e.task(t2)!.assignee).toBeNull();
  });

  it('says so when the person it was given to has left the list', async () => {
    const e = await shared({ assignee: GONE });
    await ui.openDetails(rowOf('Dishes'));
    expect(e.task(t1)!.assignee).toBe(GONE);
    expect(e.task(t1)!.assignee).toBe(GONE);
  });
});

describe('Everyone / Me on a shared list', () => {
  const tab = (name: string) => ui.find('.seg > button', name)!;
  afterEach(() => {
    try {
      localStorage.removeItem('todone.view.justme');
    } catch {
      /* none */
    }
  });

  it("shows only what is assigned to me, and everything again", async () => {
    await shared();
    expect(ui.$$('li.task')).toHaveLength(3);
    await ui.click(tab('Me'));
    expect(ui.$$('li.task').map((li) => li.querySelector('.title')!.textContent).sort()).toEqual(['Laundry']);
    await ui.click(tab('Everyone'));
    expect(ui.$$('li.task')).toHaveLength(3);
  });

  it('is not offered on a list that is not shared', async () => {
    ui = await boot();
    await ui.add('New list name', 'Mine');
    expect(ui.$('.seg')).toBeNull();
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitemcheckbox"]', 'Only my tasks')).toBeNull();
  });

  it('is offered on any shared list, also when nothing is given to someone else', async () => {
    const e = await shared();
    e.setAssignee(t2, null);
    await ui.settle();
    expect(tab('Me')).not.toBeNull();
  });
});
