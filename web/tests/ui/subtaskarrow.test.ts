// @vitest-environment jsdom
// Asked for: giving a task its first subtask should not go through "Subtasks" in its details. Every row has a › to the
// task's page; on a task with nothing under it, the cursor is waiting in the add box.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MAX_TASK_DEPTH } from '../../src/lib/schema';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  document.body.classList.remove('docked');
  document.querySelectorAll('.keyboard-holder').forEach((el) => el.remove());
});
const media = (hit: string) => {
  window.matchMedia = ((q: string) => ({ matches: q === hit, media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
};

async function chores() {
  ui = await boot();
  media('nothing');
  const e = ui.app.engine!;
  const list = e.createList('Chores');
  const milk = e.addTask(list, 'Milk')!;
  const clean = e.addTask(list, 'Spring clean')!;
  e.addTask(list, 'Windows', { parent: clean });
  await ui.go(`#/l/${list}`);
  return { e, list, milk, clean };
}
const arrow = (title: string) => ui.find('li.task', title)!.querySelector<HTMLButtonElement>('.zoom-go');
const addBox = () => ui.$<HTMLInputElement>('form.composer input')!;
async function press(title: string) {
  await ui.click(arrow(title));
  await ui.settle();
}

describe('the › on a row', () => {
  it('is on a task with nothing under it, and names it', async () => {
    await chores();
    expect(arrow('Milk')!.getAttribute('aria-label')).toBe('Subtasks of “Milk”');
    expect(arrow('Spring clean')).not.toBeNull();
  });

  it('opens that task\'s page with the cursor in the add box, so typing adds the first subtask', async () => {
    const t = await chores();
    await press('Milk');
    expect(ui.$('.zoom-title')!.textContent).toBe('Milk');
    expect(ui.$('.sheet')).toBeNull();
    expect(document.activeElement).toBe(addBox());
    await ui.add('New task under “Milk”', 'Oat milk');
    expect(t.e.tasks(t.list, t.milk).map((x) => x.title)).toEqual(['Oat milk']);
  });

  it('on a task with subtasks shows them and leaves the cursor alone', async () => {
    await chores();
    await press('Spring clean');
    expect(ui.text()).toContain('Windows');
    expect(document.activeElement).not.toBe(addBox());
  });

  it('does not change what tapping the name does', async () => {
    await chores();
    await ui.click(ui.find('li.task', 'Milk')!.querySelector('.task-main'));
    expect(ui.$('.sheet')!.getAttribute('aria-label')).toBe('Milk');
    expect(ui.$('.zoom-title')).toBeNull();
  });

  it('on a computer puts no details beside the page, even with another task\'s open', async () => {
    const t = await chores();
    media('(min-width: 960px)');
    await ui.click(ui.find('li.task', 'Spring clean')!.querySelector('.task-main'));
    await ui.go(`#/l/${t.list}/t/${t.clean}`);
    await press('Milk');
    await ui.settle();
    expect(ui.$('.zoom-title')!.textContent).toBe('Milk');
    expect(ui.$('.sheet')).toBeNull();
    expect(document.activeElement).toBe(addBox());
  });

  it('holds an iPhone keyboard up from the tap until the add box has it', async () => {
    await chores();
    media('(pointer: coarse)');
    const seen: Element[] = [];
    const note = (ev: Event) => seen.push(ev.target as Element);
    document.addEventListener('focusin', note, true);
    await press('Milk');
    document.removeEventListener('focusin', note, true);
    expect(seen[0].className).toBe('keyboard-holder');
    expect(seen.at(-1)).toBe(addBox());
    expect(document.querySelector('.keyboard-holder')).toBeNull();
  });

  it('is not offered where nothing can be added: the deepest level, and while picking several', async () => {
    const t = await chores();
    let parent = t.milk;
    for (let d = 2; d <= MAX_TASK_DEPTH; d++) parent = t.e.addTask(t.list, `Level ${d}`, { parent })!;
    await ui.go(`#/l/${t.list}/z/${t.e.task(parent)!.parentId}`);
    expect(arrow(`Level ${MAX_TASK_DEPTH}`)).toBeNull();
    await ui.go(`#/l/${t.list}`);
    ui.app.selecting = true;
    await ui.settle();
    expect(ui.$('.zoom-go')).toBeNull();
    ui.app.selecting = false;
  });
});

describe('the details', () => {
  it('have a Subtasks row only when there are subtasks', async () => {
    const t = await chores();
    await ui.go(`#/l/${t.list}/t/${t.milk}`);
    expect(ui.$('.sheet .subs-link')).toBeNull();
    await ui.go(`#/l/${t.list}/t/${t.clean}`);
    expect(ui.$('.sheet .subs-link')!.textContent).toContain('0 of 1 done');
  });
});
