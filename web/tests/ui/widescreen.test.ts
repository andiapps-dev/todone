// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
  document.body.classList.remove('docked');
});

/** Pretend the window is (or is not) wide enough for two panes. */
function screen(wide: boolean) {
  window.matchMedia = ((q: string) => ({ matches: wide && q.includes('960px'), media: q, addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
}

async function twoLists(o: { keepStorage?: boolean } = {}) {
  const saved = o.keepStorage ? localStorage.getItem('todone.sidebar.width') : null;
  ui = await boot({ before: () => saved !== null && localStorage.setItem('todone.sidebar.width', saved) });
  await ui.add('New list name', 'Groceries');
  await ui.go('#/');
  await ui.add('New list name', 'Chores');
  await ui.add('New task', 'Dishes');
  return ui.app.engine!;
}

describe('the lists on the left', () => {
  it('has the views and every list, with the open one marked', async () => {
    await twoLists();
    const names = ui.$$('.sidebar .side-name').map((n) => n.textContent);
    expect(names).toEqual(['Today', 'Upcoming', 'Important', 'Chores', 'Groceries', 'Search', 'Reminders', 'Settings', 'Help', 'Trash']); // views, lists, then the rest
    expect(ui.$('.sidebar a[aria-current="page"] .side-name')!.textContent).toBe('Chores');
  });

  it('switches list with one click, and marks the view being looked at', async () => {
    const e = await twoLists();
    const groceries = e.listIds().find((id) => e.listName(id) === 'Groceries')!;
    await ui.click(ui.find('.sidebar a', 'Groceries'));
    expect(location.hash).toBe(`#/l/${groceries}`);
    await ui.click(ui.find('.sidebar a', 'Today'));
    expect(ui.$('.sidebar a[aria-current="page"] .side-name')!.textContent).toBe('Today');
  });

  it('shows how many are left, and leaves archived lists out', async () => {
    const e = await twoLists();
    const chores = ui.find('.sidebar a', 'Chores')!;
    expect(chores.querySelector('.side-count')!.textContent).toBe('1');
    const id = e.listIds().find((x) => e.listName(x) === 'Groceries')!;
    e.setPrefs(id, { archived: true });
    await ui.settle();
    expect(ui.find('.sidebar a', 'Groceries')).toBeNull();
  });

  it('is not there before sign-in', async () => {
    ui = await boot({ user: null });
    expect(ui.$('.sidebar')).toBeNull();
  });
});

describe('resizing the lists panel', () => {
  const handle = () => ui.$<HTMLElement>('.side-resize')!;
  const width = () => document.documentElement.style.getPropertyValue('--side');
  const press = async (key: string, shiftKey = false) => {
    handle().dispatchEvent(new KeyboardEvent('keydown', { key, shiftKey, bubbles: true }));
    await ui.settle();
  };
  afterEach(() => {
    try {
      localStorage.removeItem('todone.sidebar.width');
    } catch {
      /* nothing to clear */
    }
  });

  it('starts at the usual width, and the arrow keys change it', async () => {
    await twoLists();
    expect(width()).toBe('264px');
    await press('ArrowRight');
    expect(width()).toBe('280px');
    await press('ArrowLeft', true);
    expect(width()).toBe('232px');
    expect(handle().getAttribute('aria-valuenow')).toBe('232');
  });

  it('never gets narrower than the names need or wider than half a laptop', async () => {
    await twoLists();
    await press('Home');
    expect(width()).toBe('200px');
    await press('ArrowLeft', true);
    expect(width()).toBe('200px');
    await press('End');
    expect(width()).toBe('480px');
    await press('ArrowRight', true);
    expect(width()).toBe('480px');
  });

  it('is remembered, and a double-click puts it back', async () => {
    await twoLists();
    await press('ArrowRight', true);
    expect(localStorage.getItem('todone.sidebar.width')).toBe('312');
    ui.close();
    await twoLists({ keepStorage: true });
    expect(width()).toBe('312px');
    handle().dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
    await ui.settle();
    expect(width()).toBe('264px');
  });

  it('follows the pointer while dragging', async () => {
    await twoLists();
    const h = handle();
    // jsdom 31 refuses to capture a pointer that is not active, as a browser would; these events are not a real pointer.
    h.setPointerCapture = () => {};
    h.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, cancelable: true }));
    h.dispatchEvent(new MouseEvent('pointermove', { bubbles: true, clientX: 350 }));
    await ui.settle();
    expect(width()).toBe('350px');
    h.dispatchEvent(new MouseEvent('pointerup', { bubbles: true }));
    await ui.settle();
    expect(localStorage.getItem('todone.sidebar.width')).toBe('350');
  });
});

describe('a task\'s details on a wide screen', () => {
  it('sit beside the list, which stays usable, and tell the layout to make room', async () => {
    await twoLists();
    screen(true);
    await ui.openDetails(ui.$('li.task'));
    expect(ui.$('.sheet.docked')).not.toBeNull();
    expect(ui.$('.sheet-backdrop')).toBeNull();
    expect(document.body.classList.contains('docked')).toBe(true);
    expect(document.body.style.overflow).not.toBe('hidden');
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('.sheet')).toBeNull();
    expect(document.body.classList.contains('docked')).toBe(false);
  });

  it('are the usual sheet over a dimmed page on a narrow one', async () => {
    await twoLists();
    screen(false);
    await ui.openDetails(ui.$('li.task'));
    expect(ui.$('.sheet.docked')).toBeNull();
    expect(ui.$('.sheet-backdrop')).not.toBeNull();
    expect(document.body.style.overflow).toBe('hidden');
  });

  it('other sheets stay modal even on a wide screen', async () => {
    await twoLists();
    screen(true);
    await ui.click(ui.$('button[aria-label="List options"]'));
    await ui.clickText('[role="menuitem"]', 'List appearance');
    expect(ui.$('.sheet-backdrop')).not.toBeNull();
    expect(ui.$('.sheet.docked')).toBeNull();
  });
});
