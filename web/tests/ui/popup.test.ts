// @vitest-environment jsdom
// The reminder and date popups: every way in and every way out, and what happens to what is underneath.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { dueAt } from '../../src/lib/when';
import { boot } from './harness';
import { openRemind, openRepeat, pickDay, setReminderAt, whenItem } from './pick';

vi.setConfig({ testTimeout: 30_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function list(titles = ['Dentist']) {
  ui = await boot();
  await ui.add('New list name', 'Home');
  for (const t of [...titles].reverse()) await ui.add('New task', t);
  const e = ui.app.engine!;
  const id = e.listIds()[0];
  return { e, id, task: (title: string) => e.tasks(id, null).find((t) => t.title === title)! };
}
async function details(due: string | null = null) {
  const c = await list();
  if (due) c.e.setDue(c.task('Dentist').id, due);
  await ui.settle();
  await ui.openDetails(ui.$('li.task'));
  return c;
}
const escape = async () => {
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
  await ui.settle();
};
const outside = async () => {
  await ui.click(ui.$('.sheet-backdrop.over'));
};
const menu = async (title = 'Dentist') => {
  const li = ui.$$('li.task').find((l) => l.querySelector('.title')?.textContent === title)!;
  li.querySelector('.task-line')!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
  await ui.settle();
};
const dueButton = () => ui.$('.due-quick .pick-date');

describe('closing a popup leaves what is underneath', () => {
  it.each([
    ['reminder', async () => openRemind(ui), '.rem-popup'],
    ['date', async () => ui.click(dueButton()), '.sheet.popup .cal'],
  ] as const)('the %s popup: Escape, then a tap outside', async (_name, open, shown) => {
    const { e, task } = await details();
    for (const close of [escape, outside]) {
      await open();
      expect(ui.$(shown)).not.toBeNull();
      await close();
      expect(ui.$(shown)).toBeNull();
      expect(ui.$('.rem-section'), 'the task is still open').not.toBeNull();
    }
    expect(task('Dentist').due).toBeNull();
    expect(e.reminderEntries(task('Dentist').id)).toHaveLength(0);
    await escape(); // and now Escape reaches the task
    expect(ui.$('.rem-section')).toBeNull();
  });
});

describe('from the task menu', () => {
  it('Remind me takes the menu\'s place, for that task', async () => {
    const { e, task } = await list(['Dentist', 'Bins']);
    await menu('Bins');
    await ui.clickText('.action-list button', 'Remind me');
    expect(ui.$('.actions')).toBeNull();
    expect(ui.$$('.sheet')).toHaveLength(1);
    await ui.click(whenItem(ui, 'Pick date & time'));
    await setReminderAt(ui, '2031-05-04', '08:15');
    expect(e.reminderEntries(task('Bins').id).map((r) => r.at)).toEqual([dueAt('2031-05-04', '08:15')]);
    expect(e.reminderEntries(task('Dentist').id)).toHaveLength(0);
    expect(ui.$$('.sheet')).toHaveLength(0);
  });

  it('Pick date sets the date and closes the popup and the menu together', async () => {
    const { task } = await list();
    await menu();
    await ui.click(ui.$('.actions .pick-date'));
    expect(ui.$('.sheet.popup .cal')).not.toBeNull();
    await pickDay(ui, '2031-05-04', '.sheet.popup');
    expect(task('Dentist').due).toBe('2031-05-04');
    expect(ui.$$('.sheet')).toHaveLength(0);
  });
});

describe('from several selected tasks', () => {
  it('Pick date in the drop-down dates them all from the same popup', async () => {
    const { task } = await list(['A', 'B', 'C']);
    await menu('A');
    await ui.clickText('.action-list button', 'Select tasks');
    await ui.click(ui.$$('li.task')[1].querySelector('.task-main'));
    await ui.click(ui.$('.select-bar button[aria-label="Date: schedule the selected tasks"]'));
    await ui.clickText('[role="menuitem"]', 'Pick date');
    expect(ui.$('.sheet.popup .cal')).not.toBeNull();
    await pickDay(ui, '2031-05-04', '.sheet.popup');
    expect([task('A').due, task('B').due, task('C').due]).toEqual(['2031-05-04', '2031-05-04', null]);
    expect(ui.$('.sheet.popup')).toBeNull();
  });
});

describe('when things change under an open popup', () => {
  it('says so if the task is deleted', async () => {
    const { e, task } = await details();
    await openRemind(ui);
    e.deleteTask(task('Dentist').id);
    await ui.settle();
    expect(ui.$('.rem-popup')).toBeNull();
    expect(ui.$('.sheet.popup')!.textContent).toContain('That task is no longer there');
    await escape();
    expect(ui.$('.sheet.popup')).toBeNull();
  });

  it.each([
    ['reminder', async () => openRemind(ui)],
    ['date', async () => ui.click(dueButton())],
  ] as const)('goes away when the person goes elsewhere (%s)', async (_name, open) => {
    await details();
    await open();
    await ui.go('#/settings');
    expect(ui.$('.sheet.popup')).toBeNull();
  });
});

describe('inside the reminder popup', () => {
  it('Back returns to the list from the calendar and from the due day', async () => {
    await details('2031-05-04');
    await openRemind(ui);
    for (const [item, shows] of [['Pick date & time', '.rem-picker'], ['On the due day', '.time-pick']]) {
      await ui.click(whenItem(ui, item));
      expect(ui.$(`.rem-popup ${shows}`)).not.toBeNull();
      await ui.click(ui.$('.rem-popup [aria-label="Back"]'));
      expect(ui.$(`.rem-popup ${shows}`)).toBeNull();
      expect(whenItem(ui, 'Tomorrow morning')).not.toBeNull();
    }
  });

  it('offers the day before a due date', async () => {
    const { e, task } = await details('2031-05-04');
    await openRemind(ui);
    await ui.click(whenItem(ui, '9:00 the day before'));
    expect(e.reminderEntries(task('Dentist').id).map((r) => r.at)).toEqual([dueAt('2031-05-03', '09:00')]);
  });

  it('opens a repeating reminder with its repeat showing, and no way back to the list', async () => {
    const { e, task } = await details();
    await openRemind(ui);
    await ui.click(whenItem(ui, 'Pick date & time'));
    await openRepeat(ui);
    const repeat = ui.$<HTMLSelectElement>('select[aria-label="Repeat this reminder"]')!;
    repeat.value = 'daily';
    repeat.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    await setReminderAt(ui, '2031-05-04', '10:45');
    await ui.click(ui.$('.rem-row .rem-text'));
    expect(ui.$('.sheet.popup')!.getAttribute('aria-label')).toBe('Change reminder');
    expect(ui.$('.rem-popup [aria-label="Back"]')).toBeNull();
    expect(ui.$<HTMLSelectElement>('select[aria-label="Repeat this reminder"]')!.value).toBe('daily');
    expect(ui.$('.rem-popup .other-time')!.getAttribute('aria-expanded')).toBe('true'); // 10:45 is not a chip time
    expect(ui.$('.rem-summary')!.textContent).toContain('10:45');
    expect(e.reminderEntries(task('Dentist').id)).toHaveLength(1);
  });
});

describe('on a wide screen', () => {
  it('sits beside the button that opened it, without dimming the page', async () => {
    await details();
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: true, media: q, addEventListener() {}, removeEventListener() {} }));
    for (const open of [async () => openRemind(ui), async () => ui.click(dueButton())]) {
      await open();
      const pop = ui.$<HTMLElement>('.sheet.popup')!;
      expect(pop.classList.contains('popover')).toBe(true);
      expect(pop.style.top).toMatch(/px$/);
      expect(pop.style.left).toMatch(/px$/);
      expect(ui.$('.sheet-backdrop.over')!.classList.contains('clear')).toBe(true);
      await escape();
      expect(ui.$('.sheet.popup')).toBeNull();
    }
  });

  it('moves up when it grows past the bottom, and becomes a bottom sheet when the window narrows', async () => {
    await details();
    const query = { matches: true, addEventListener: (_: string, f: () => void) => listeners.add(f), removeEventListener: (_: string, f: () => void) => listeners.delete(f) };
    const listeners = new Set<() => void>();
    vi.stubGlobal('matchMedia', () => query);
    const grown: (() => void)[] = [];
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(f: () => void) {
          grown.push(f);
        }
        observe() {}
        disconnect() {}
      },
    );
    let height = 200;
    const tall = vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(() => height);
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ top: 480, bottom: 500, left: 100, right: 200 } as DOMRect);
    try {
      await openRemind(ui);
      const pop = ui.$<HTMLElement>('.sheet.popup')!;
      expect([pop.style.top, pop.style.left]).toEqual(['506px', '100px']); // just under the button
      height = 400; // the calendar opens
      grown.at(-1)!();
      await ui.settle();
      expect(pop.style.top).toBe(`${window.innerHeight - 400 - 8}px`);
      query.matches = false;
      for (const f of listeners) f();
      await ui.settle();
      expect(pop.classList.contains('popover')).toBe(false);
    } finally {
      tall.mockRestore();
      rect.mockRestore();
    }
  });
});
