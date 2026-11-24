// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

/** A list with the given tasks, then the first task's details open. */
async function openFirst(tasks: string[] = ['Eggs'], list = 'Groceries') {
  ui = await boot();
  await ui.add('New list name', list);
  for (const t of [...tasks].reverse()) await ui.add('New task', t); // new tasks go to the top: add last-first to read in order
  await ui.openDetails(ui.$('li.task'));
  expect(ui.$('.sheet')).not.toBeNull();
  return ui;
}
/** The address of the list itself (the details of a task open over its own page; closing them by address lands on the list). */
const listTop = (): string => /^#\/l\/[0-9a-f-]{36}/.exec(location.hash)![0];
const sheet = () => ui.$('.sheet')!;
const subs = () => ui.$$('.sheet li.sub .sub-title').map((s) => s.textContent!.trim());
const setField = async (sel: string, value: string, event = 'change') => {
  const el = ui.$<HTMLInputElement>(sel)!;
  el.value = value;
  el.dispatchEvent(new Event(event, { bubbles: true }));
  await ui.settle();
};

describe('opening a task', () => {
  it('shows its details and puts the task in the address, so Back closes it', async () => {
    await openFirst(['Eggs', 'Milk']);
    expect(location.hash).toContain('/t/');
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Eggs');
    await ui.go(listTop());
    expect(ui.$('.sheet')).toBeNull();
    expect(ui.titles()).toEqual(['Eggs', 'Milk']);
  });

  it('renames the task', async () => {
    await openFirst();
    await setField('.sheet .sheet-title', '  Free-range eggs ');
    await ui.go(listTop());
    expect(ui.titles()).toEqual(['Free-range eggs']);
  });

  it('keeps the old title when the new one is blank', async () => {
    await openFirst();
    await setField('.sheet .sheet-title', '   ');
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Eggs');
  });

  it('is finished from the sheet, and unfinished again', async () => {
    await openFirst(['Eggs', 'Milk']);
    await ui.click(ui.$('.sheet-title-row .check'));
    expect(ui.$<HTMLInputElement>('.sheet-title-row .check')!.checked).toBe(true);
    expect(ui.$('.sheet-title-row .check')!.getAttribute('aria-label')).toBe('Mark not done');
    await ui.click(ui.$('.sheet-title-row .check'));
    expect(ui.$('.sheet-title-row .check')!.getAttribute('aria-label')).toBe('Mark done');
  });

  it('is starred as Important, and the star shows on the list row', async () => {
    await openFirst();
    expect(ui.$('.sheet .star-btn')!.getAttribute('aria-pressed')).toBe('false');
    await ui.click(ui.$('.sheet .star-btn'));
    expect(ui.$('.sheet .star-btn')!.getAttribute('aria-pressed')).toBe('true');
    await ui.go(listTop());
    expect(ui.$('li.task .star-btn.on')).not.toBeNull();
    await ui.click(ui.$('li.task .star-btn.on')); // and off again from the row, without opening the task
    expect(ui.$('li.task .star-btn.on')).toBeNull();
    expect(ui.$('.sheet')).toBeNull();
  });

  it('keeps notes, and they are still there when the task is opened again', async () => {
    await openFirst();
    await setField('.sheet textarea.notes', 'Free range, dozen');
    await ui.go(listTop());
    await ui.openDetails(ui.$('li.task'));
    expect(ui.$<HTMLTextAreaElement>('.sheet textarea.notes')!.value).toBe('Free range, dozen');
  });

  it('says who last changed it', async () => {
    await openFirst();
    expect(ui.$('.sheet .who')!.textContent).toContain('Last changed by');
  });
});

describe('subtasks', () => {
  it('are added one by one, and a blank one is ignored', async () => {
    await openFirst();
    await ui.add('New subtask', '   ');
    expect(subs()).toEqual([]);
    for (const s of ['Free range', 'Brown', 'Dozen']) await ui.add('New subtask', s);
    expect(subs()).toEqual(['Free range', 'Brown', 'Dozen']);
    expect(ui.$('.sheet .subs-section h2')!.textContent).toContain('0/3');
  });

  it('Check all and Uncheck all tick every one, report how many, and can be undone', async () => {
    await openFirst();
    for (const s of ['A', 'B', 'C']) await ui.add('New subtask', s);
    await ui.clickText('.bulk .link-btn', 'Check all');
    expect(ui.$$<HTMLInputElement>('.sheet li.sub .check').every((c) => c.checked)).toBe(true);
    expect(ui.$('.toast')!.textContent).toContain('Checked 3 subtasks');
    await ui.click(ui.$('.toast .link'));
    expect(ui.$$<HTMLInputElement>('.sheet li.sub .check').every((c) => !c.checked)).toBe(true);
    await ui.clickText('.bulk .link-btn', 'Uncheck all'); // nothing to uncheck: says nothing, changes nothing
    expect(ui.$('.toast')).toBeNull();
    // The parent keeps its own status through all of that.
    expect(ui.$<HTMLInputElement>('.sheet-title-row .check')!.checked).toBe(false);
  });

  it('are ticked individually and shown as progress', async () => {
    await openFirst();
    for (const s of ['A', 'B']) await ui.add('New subtask', s);
    await ui.click(ui.$('.sheet li.sub .check'));
    expect(ui.$('.sheet .subs-section h2')!.textContent).toContain('1/2');
  });

  it('are renamed in place', async () => {
    await openFirst();
    await ui.add('New subtask', 'Brwn');
    await ui.click(ui.$('.sheet li.sub .sub-title'));
    const edit = ui.$<HTMLInputElement>('.sheet input.sub-edit')!;
    edit.value = 'Brown';
    edit.dispatchEvent(new Event('input', { bubbles: true }));
    edit.dispatchEvent(new FocusEvent('blur'));
    await ui.settle();
    expect(subs()).toEqual(['Brown']);
  });

  it('are deleted, with Undo', async () => {
    await openFirst();
    await ui.add('New subtask', 'A');
    await ui.click(ui.$('.sheet li.sub button[aria-label^="Delete"]'));
    expect(subs()).toEqual([]);
    await ui.click(ui.$('.toast .link'));
    expect(subs()).toEqual(['A']);
  });

  it('can be opened for their own due date and reminder, and say what they belong to', async () => {
    await openFirst();
    await ui.add('New subtask', 'Free range');
    await ui.click(ui.$('.sheet li.sub button[aria-label^="Details for"]'));
    expect(ui.$('.sheet .parent-link')!.textContent).toContain('Eggs');
    expect(ui.$('input[aria-label="New subtask"]')).not.toBeNull(); // a subtask can have subtasks of its own
    expect(ui.$('.sheet .move-btn')).not.toBeNull(); // a subtask can be moved too
    await ui.click(ui.$('.sheet .parent-link'));
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Eggs');
  });

  it('can be pasted as several lines at once', async () => {
    await openFirst();
    const input = ui.$<HTMLInputElement>('input[aria-label="New subtask"]')!;
    const ev = new Event('paste', { bubbles: true, cancelable: true }) as Event & { clipboardData: unknown };
    ev.clipboardData = { getData: () => '- Rice\n- Beans' };
    input.dispatchEvent(ev);
    await ui.settle();
    expect(ev.defaultPrevented).toBe(true);
    await ui.clickText('.sheet .btn.primary', 'Add 2');
    expect(subs()).toEqual(['Rice', 'Beans']);
  });
});

describe('due date', () => {
  it('is set by a shortcut and cleared', async () => {
    await openFirst();
    await ui.clickText('.presets[aria-label="Due date shortcuts"] .chip-btn', 'Tomorrow');
    expect(ui.$('.due-quick .chip-btn.on')!.textContent).toBe('Tomorrow');
    expect(ui.$<HTMLInputElement>('input[aria-label="Due date"]')!.value).not.toBe('');
    await ui.click(ui.$('button[aria-label="Clear due date"]'));
    expect(ui.$<HTMLInputElement>('input[aria-label="Due date"]')!.value).toBe('');
  });

  it('is set by typing a date', async () => {
    await openFirst();
    await setField('input[aria-label="Due date"]', '2031-05-04');
    expect(ui.$('.due-quick .custom-due')!.textContent).toMatch(/May 4|2031/); // a date that is not a shortcut is its own chip
    await ui.go(listTop());
    expect(ui.$('li.task')!.textContent).toMatch(/May|2031/);
  });
});

describe('reminders', () => {
  it('are added from a shortcut, listed, and removed', async () => {
    await openFirst();
    const first = ui.$$('.presets[aria-label="Remind me"] .chip-btn')[0];
    expect(first).toBeTruthy();
    await ui.click(first);
    expect(first.textContent).toBe('In 1 hour');
    expect(ui.$$('.rem-row')).toHaveLength(1);
    expect(ui.$('.rem-row')!.textContent).toContain('🔔');
    expect(ui.text()).toContain('Reminder set');
    await ui.click(ui.$('.rem-row button[aria-label^="Remove the reminder"]'));
    expect(ui.$$('.rem-row')).toHaveLength(0);
    expect(ui.text()).toContain('No reminders yet');
  });

  it('are added at a picked time', async () => {
    await openFirst();
    expect(ui.$('input[aria-label="Reminder time"]')).toBeNull(); // Custom… opens it
    await ui.clickText('.presets[aria-label="Remind me"] .chip-btn', 'Custom…');
    await setField('input[aria-label="Reminder time"]', '2031-05-04T09:00');
    expect(ui.$('.rem-section')!.textContent).toMatch(/May 4|2031/);
    expect(ui.$('input[aria-label="Reminder time"]')).toBeNull(); // closes again once a time is set
  });

  it('can repeat daily, weekly on chosen days, and monthly on chosen days', async () => {
    await openFirst();
    expect(ui.$('select[aria-label="Repeat new reminders"]')).toBeNull(); // under More options
    await ui.click(ui.find('button.field-row', 'More options'));
    const repeat = ui.$<HTMLSelectElement>('select[aria-label="Repeat new reminders"]')!;
    const choose = async (v: string) => {
      repeat.value = v;
      repeat.dispatchEvent(new Event('change', { bubbles: true }));
      await ui.settle();
    };
    await choose('daily');
    expect(ui.$('select[aria-label="Time zone for new reminders"]')).not.toBeNull();
    await choose('weekly');
    const days = ui.$$('.day-picker[aria-label="Days of the week"] .day');
    expect(days).toHaveLength(7);
    await ui.click(days[1]);
    expect(ui.$$('.day-picker[aria-label="Days of the week"] .day')[1].getAttribute('aria-pressed')).toBe('true');
    await ui.click(ui.$$('.day-picker[aria-label="Days of the week"] .day')[1]); // off again
    expect(ui.$$('.day-picker[aria-label="Days of the week"] .day')[1].getAttribute('aria-pressed')).toBe('false');
    await choose('monthly');
    expect(ui.$$('.day-picker.month .day').length).toBe(32); // 1-31 and "Last day"
    await ui.click(ui.find('.day-picker.month .day', 'Last day'));
    await ui.clickText('.presets[aria-label="Remind me"] .chip-btn', 'Custom…');
    await setField('input[aria-label="Reminder time"]', '2031-05-04T09:00');
    expect(ui.$('.rem-row')!.textContent).toMatch(/month|last/i);
    await choose('');
    expect(ui.$('.day-picker')).toBeNull();
  });
});

describe('moving and deleting', () => {
  it('moves a task to another list, with Undo, and marks the list it is in', async () => {
    ui = await boot();
    await ui.add('New list name', 'Finished');
    await ui.click(ui.$('a.back-btn'));
    await ui.add('New list name', 'Groceries');
    await ui.add('New task', 'Salsa');
    await ui.openDetails(ui.$('li.task'));
    await ui.click(ui.$('.move-btn'));
    const picks = ui.$$('.action-list[aria-label="Move to"] button').map((b) => b.textContent!.trim());
    expect(picks).toHaveLength(2); // the other list, and this one (marked) for moving within it
    expect(picks[0]).toContain('Finished');
    expect(picks[1]).toContain('Groceries (this list)');
    await ui.click(ui.find('.action-list[aria-label="Move to"] button', 'Finished'));
    await ui.click(ui.find('.action-list button', 'Top of Finished'));
    expect(ui.$('.toast')!.textContent).toContain('Moved to Finished');
    expect(ui.titles()).toEqual([]);
    await ui.click(ui.$('.toast .link')); // Undo puts the task back, and you are inside its page again
    await ui.go(listTop());
    expect(ui.titles()).toEqual(['Salsa']);
  });

  it('deletes a task, with Undo', async () => {
    await openFirst(['Eggs', 'Milk']);
    await ui.click(ui.$('.trash-btn'));
    expect(ui.$('.sheet')).toBeNull();
    expect(ui.titles()).toEqual(['Milk']);
    await ui.click(ui.$('.toast .link')); // Undo puts it back, and you are inside its page again
    await ui.go(listTop());
    expect(ui.titles().sort()).toEqual(['Eggs', 'Milk']);
  });
});
