// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MAX_TASK_DEPTH } from '../../src/lib/schema';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const PLAN = `# Birthday Party

- [ ] Decisions
    - [ ] Alex's clothes
        - [x] Shirt
        - [ ] Shoes
    - [x] Music
- [ ] Preparation
    - [ ] Day of
        - [ ] At home
            - [ ] Order pies
            - [ ] Napkins
`;

async function listOpen(name = 'Party') {
  ui = await boot();
  await ui.add('New list name', name);
  return ui;
}
const openImport = async () => {
  await ui.click(ui.$('button[aria-label="List options"]'));
  await ui.clickText('[role="menuitem"]', 'Import a checklist');
};
const paste = (text: string) => ui.type(ui.$('textarea[aria-label="Outline to import"]'), text);
const preview = () => ui.$$('.outline-preview li').map((li) => [li.textContent!.replace(/\s+/g, ' ').trim(), li.getAttribute('data-depth')]);
const topTitles = () => ui.$$('ul.tasks > li.task > .task-line .title').map((t) => t.textContent!.trim());

describe('importing a checklist into a list', () => {
  it('is offered in the list menu, for an existing list only', async () => {
    await listOpen();
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Import a checklist')).not.toBeNull();
    // There is no way in from the home page: importing never creates a list.
    await ui.click(ui.find('[role="menuitem"]', 'Import a checklist'));
    expect(ui.$('.sheet h2')!.textContent).toBe('Import into “Party”');
    await ui.go('#/');
    expect(ui.find('[role="menuitem"], button, a', 'Import a checklist')).toBeNull();
  });

  it('starts empty, and cannot import nothing', async () => {
    await listOpen();
    await openImport();
    expect(ui.find('.import .btn.primary', 'Import')!.hasAttribute('disabled')).toBe(true);
    expect(ui.$('.outline-preview')).toBeNull();
    await paste('   \n\n');
    expect(ui.find('.import .btn.primary', 'Import')!.hasAttribute('disabled')).toBe(true);
  });

  it('shows what it understood, indented like the result, before anything is added', async () => {
    await listOpen();
    await openImport();
    await paste(PLAN);
    expect(ui.$('.import-summary')!.textContent).toMatch(/2 tasks, 8 subtasks, 2 already done/);
    expect(preview().slice(0, 5)).toEqual([
      ['☐ Decisions', '1'],
      ['☐ David\'s clothes', '2'],
      ['☑ Shirt', '3'],
      ['☐ Shoes', '3'],
      ['☑ Music', '2'],
    ]);
    expect(ui.$('.import-note')!.textContent).toContain('Left out the title line “Birthday Party”');
    expect(ui.$('.import-note')!.textContent).not.toContain('Tasks go'); // nothing needed folding
    expect(topTitles()).toEqual([]); // not added yet
  });

  it('adds every task at its level, with the done marks, and says what it added', async () => {
    await listOpen();
    await openImport();
    await paste(PLAN);
    await ui.click(ui.find('.import .btn.primary', 'Import 10 items'));
    expect(ui.$('.sheet')).toBeNull();
    expect(ui.$('.toast')!.textContent).toContain('Imported 2 tasks and 8 subtasks');
    expect(topTitles()).toEqual(['Decisions', 'Preparation']);
    const e = ui.app.engine!;
    const list = e.listIds()[0];
    const byTitle = (t: string) => e.searchIndex().find((i) => i.title === t)!;
    expect(e.depth(byTitle('Order pies').id)).toBe(4);
    expect(byTitle('Order pies').path).toBe('Preparation › Day of › At home');
    expect(e.task(byTitle('Shirt').id)!.completed).toBe(true);
    expect(e.task(byTitle('Shoes').id)!.completed).toBe(false);
    expect(e.stats(list, ui.app.today())).toMatchObject({ tasks: 2, subtasks: 8, subtasksDone: 2 });
  });

  it('Undo takes the whole import back at once', async () => {
    await listOpen();
    await openImport();
    await paste(PLAN);
    await ui.click(ui.find('.import .btn.primary', 'Import'));
    await ui.click(ui.$('.toast .link'));
    expect(topTitles()).toEqual([]);
    expect(ui.app.engine!.stats(ui.app.engine!.listIds()[0], ui.app.today())).toMatchObject({ tasks: 0, subtasks: 0 });
  });

  it('adds as a block at the top, above what is already in the list, in its own order', async () => {
    await listOpen();
    await ui.add('New task', 'Existing');
    await openImport();
    await paste('- New one\n- New two');
    await ui.click(ui.find('.import .btn.primary', 'Import'));
    expect(topTitles()).toEqual(['New one', 'New two', 'Existing']);
  });

  it('works on plain indented text with no bullets', async () => {
    await listOpen();
    await openImport();
    await paste('Garage\n  Shelves\n  Bikes\nKitchen');
    expect(ui.$('.import-summary')!.textContent).toContain('2 tasks, 2 subtasks');
    await ui.click(ui.find('.import .btn.primary', 'Import'));
    expect(topTitles()).toEqual(['Garage', 'Kitchen']);
  });

  it('folds anything deeper than the limit beside its parent, and says so', async () => {
    await listOpen();
    await openImport();
    const names = Array.from({ length: MAX_TASK_DEPTH + 1 }, (_, i) => `T${i + 1}`);
    await paste(names.map((n, i) => `${'  '.repeat(i)}${n}`).join('\n'));
    expect(ui.$('.import-note')!.textContent).toContain(`Tasks go ${MAX_TASK_DEPTH} levels deep, so 1 deeper line was added next to its parent`);
    expect(preview().map((r) => r[0]).slice(-2)).toEqual([`☐ T${MAX_TASK_DEPTH}`, `☐ T${MAX_TASK_DEPTH} › T${MAX_TASK_DEPTH + 1}`]);
    await ui.click(ui.find('.import .btn.primary', 'Import'));
    const e = ui.app.engine!;
    const folded = e.searchIndex().find((i) => i.title === `T${MAX_TASK_DEPTH} › T${MAX_TASK_DEPTH + 1}`)!;
    expect(e.depth(folded.id)).toBe(MAX_TASK_DEPTH);
  });

  it('shows only the first rows of a long import and counts the rest', async () => {
    await listOpen();
    await openImport();
    await paste(Array.from({ length: 30 }, (_, i) => `task ${i}`).join('\n'));
    expect(ui.$$('.outline-preview li')).toHaveLength(14);
    expect(ui.text()).toContain('…and 16 more.');
    expect(ui.find('.import .btn.primary', 'Import 30 items')).not.toBeNull();
  });

  it('warns when the import is cut at the limit', async () => {
    await listOpen();
    await openImport();
    await paste(Array.from({ length: 310 }, (_, i) => `task ${i}`).join('\n'));
    expect(ui.$('.import .problem')!.textContent).toContain('Only the first 300 lines will be imported; 10 more were left out');
  });

  it('warns about a title that had to be cut', async () => {
    await listOpen();
    await openImport();
    await paste('x'.repeat(600));
    expect(ui.$('.import-note')!.textContent).toContain('1 very long title was cut to 500 characters');
  });
});

describe('importing from a file', () => {
  const choose = async (file: File) => {
    const input = ui.$<HTMLInputElement>('input[type="file"]')!;
    Object.defineProperty(input, 'files', { value: [file], configurable: true });
    input.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle(8);
  };

  it('fills the same box, so it can still be checked and edited', async () => {
    await listOpen();
    await openImport();
    await choose(new File([PLAN], 'party.md', { type: 'text/markdown' }));
    expect(ui.$<HTMLTextAreaElement>('textarea[aria-label="Outline to import"]')!.value).toBe(PLAN);
    expect(ui.text()).toContain('Loaded party.md');
    expect(ui.$('.import-summary')!.textContent).toContain('2 tasks, 8 subtasks');
    await paste(PLAN + '- Extra');
    expect(ui.$('.import-summary')!.textContent).toContain('3 tasks');
  });

  it('refuses a file that is far too big to be a checklist', async () => {
    await listOpen();
    await openImport();
    await choose(new File(['x'.repeat(1_100_000)], 'big.txt', { type: 'text/plain' }));
    expect(ui.$('.import [role="alert"]')!.textContent).toContain('too big');
    expect(ui.$<HTMLTextAreaElement>('textarea[aria-label="Outline to import"]')!.value).toBe('');
  });

  it('says so when the file cannot be read', async () => {
    await listOpen();
    await openImport();
    const bad = new File([''], 'x.txt');
    Object.defineProperty(bad, 'text', { value: () => Promise.reject(new Error('nope')) });
    await choose(bad);
    expect(ui.$('.import [role="alert"]')!.textContent).toContain('Could not read that file');
  });
});

describe('who may import', () => {
  it('a person who can only view a list is not offered it', async () => {
    ui = await boot();
    const stamp = '0000000000001-0000-srv';
    const id = '11111111-1111-4111-8111-111111111111';
    const me = ui.app.user!;
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id, owner: { userId: 'u-o', username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 1, members: [{ userId: me.id, username: me.username, displayName: me.displayName, role: 'viewer' }] }],
        entities: [{ type: 'list', id, listId: id, fields: { name: { value: 'Shared', stamp } }, rev: 1 }],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${id}`);
    await ui.click(ui.$('button[aria-label="List options"]'));
    expect(ui.find('[role="menuitem"]', 'Import a checklist')).toBeNull();
    expect(ui.find('[role="menuitem"]', 'Add several')).toBeNull();
  });
});

describe('importing inside a task', () => {
  async function inside() {
    await listOpen();
    const e = ui.app.engine!;
    const list = e.listIds()[0];
    const party = e.addTask(list, 'Party', { index: -1 })!;
    e.addTask(list, 'Existing', { parent: party, index: -1 });
    await ui.go(`#/l/${list}/z/${party}`);
    return { e, list, party };
  }
  const openHere = async () => {
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'Import a checklist here');
  };

  it('puts the outline under the task you are in, after what is there, and Undo removes it', async () => {
    const t = await inside();
    await openHere();
    expect(ui.$('.sheet h2')!.textContent).toBe('Import under “Party”');
    await paste('- Cake\n  - Candles\n- Drinks');
    await ui.click(ui.find('button', 'Import 3 items'));
    expect(t.e.tasks(t.list, null).map((x) => x.title)).toEqual(['Party']); // nothing added at the top of the list
    expect(t.e.tasks(t.list, t.party, 'manual').map((x) => x.title)).toEqual(['Existing', 'Cake', 'Drinks']);
    const cake = t.e.tasks(t.list, t.party, 'manual')[1];
    expect(t.e.tasks(t.list, cake.id, 'manual').map((x) => x.title)).toEqual(['Candles']);
    await ui.click(ui.$('.toast button'));
    expect(t.e.tasks(t.list, t.party, 'manual').map((x) => x.title)).toEqual(['Existing']);
  });

  it('counts the levels left, and folds what is deeper than that', async () => {
    const t = await inside(); // Party is level 1, so one fewer than the limit remains
    await openHere();
    const left = MAX_TASK_DEPTH - 1;
    await paste(Array.from({ length: left + 1 }, (_, i) => `${'  '.repeat(i)}- L${i + 1}`).join('\n'));
    expect(ui.text()).toContain(`up to ${left} levels here`);
    expect(preview().map((r) => r[1]).slice(-2)).toEqual([String(left), String(left)]);
    expect(ui.text()).toContain(`Tasks go ${left} levels deep from here`);
    void t;
  });
});
