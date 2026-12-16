// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';
import { pickDue, setReminderAt, unfold } from './pick';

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
/** The titles of the open task's subtasks, read from the data (the sheet no longer lists them; its task's page does). */
const subs = () => {
  const e = ui.app.engine!;
  const list = e.listIds()[0];
  return e.tasks(list, e.tasks(list, null)[0].id).map((t) => t.title);
};
const subsRow = () => ui.$('.sheet .subs-link');
/** The first task's details opened over the list itself, not over that task's own page (where its subtasks are on show already). */
const fromTheList = async () => {
  const e = ui.app.engine!;
  const list = e.listIds()[0];
  const parent = e.tasks(list, null)[0].id;
  await ui.go(`#/l/${list}/t/${parent}`);
  return { e, list, parent };
};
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

/** Give the first task these subtasks (the details cannot: subtasks are added on the task's own page). */
const addSubs = (...titles: string[]) => {
  const e = ui.app.engine!;
  const list = e.listIds()[0];
  const parent = e.tasks(list, null)[0].id;
  for (const t of titles) e.addTask(list, t, { parent, index: -1 }); // appended, so they read in this order
  return { e, list, parent };
};

describe('subtasks', () => {
  it('are neither added nor listed in the details: that is the task\'s own page, and the details only point there', async () => {
    await openFirst();
    expect(ui.$('input[aria-label="New subtask"]')).toBeNull(); // no field to add one
    expect(subsRow()).toBeNull(); // and nothing to point to until there are some
    addSubs('Free range', 'Brown', 'Dozen');
    await ui.settle();
    expect(subs()).toEqual(['Free range', 'Brown', 'Dozen']);
    expect(ui.$('.sheet li.sub')).toBeNull(); // not listed here
    expect(subsRow()!.textContent).toContain('0 of 3 done'); // over the list, the row says how far along they are
    const { list, parent } = await fromTheList();
    await ui.go(`#/l/${list}/z/${parent}/t/${parent}`);
    expect(subsRow()).toBeNull(); // no way to a page that is already showing behind this one
    expect(ui.$('.sheet li.sub')).toBeNull();
    expect(ui.$('input[aria-label="New subtask"]')).toBeNull();
  });

  it('are counted, and the count follows ticking', async () => {
    await openFirst();
    addSubs('A', 'B');
    const { e, list, parent } = await fromTheList();
    e.setCompleted(e.tasks(list, parent)[0].id, true);
    await ui.settle();
    expect(subsRow()!.textContent).toContain('1 of 2 done');
  });

  it('count everything nested under them, at every level', async () => {
    await openFirst();
    const { e, list, parent } = await fromTheList();
    const a = e.addTask(list, 'A', { parent })!;
    e.addTask(list, 'A1', { parent: a });
    e.addTask(list, 'A2', { parent: a });
    e.setCompleted(e.tasks(list, a)[0].id, true);
    await ui.settle();
    expect(subsRow()!.textContent).toContain('1 of 3 done');
  });

  it('can be opened for their own due date and reminder, and say what they belong to', async () => {
    await openFirst();
    const { e, list } = addSubs('Free range');
    const sub = e.tasks(list, e.tasks(list, null)[0].id)[0].id;
    ui.app.openTask(list, sub);
    await ui.settle();
    expect(ui.$('.sheet .parent-link')!.textContent).toContain('Eggs');
    expect(ui.$('.sheet .move-btn')).not.toBeNull(); // a subtask can be moved too
    await ui.click(ui.$('.sheet .parent-link'));
    expect(ui.$<HTMLInputElement>('.sheet .sheet-title')!.value).toBe('Eggs');
  });
});

describe('the way to a task\'s subtasks', () => {
  it('is one row, and tapping it goes to the task\'s own page and closes the details', async () => {
    await openFirst();
    addSubs('Free range');
    const { list, parent } = await fromTheList();
    await ui.click(subsRow());
    expect(location.hash).toBe(`#/l/${list}/z/${parent}`);
    expect(ui.$('.sheet')).toBeNull();
    expect(ui.text()).toContain('Free range'); // and there they are, to tick, rename, drag or delete
  });

  it('is not shown when that page is already the one showing, so nothing is listed twice', async () => {
    await openFirst();
    addSubs('Free range');
    const { list, parent } = await fromTheList();
    await ui.click(subsRow());
    ui.app.openTask(list, parent); // the Details button on that page
    await ui.settle();
    expect(ui.$('.sheet')).not.toBeNull();
    expect(subsRow()).toBeNull();
  });

  it('is not there on a task with none: its row\'s › is the way (see subtaskarrow.test.ts)', async () => {
    await openFirst();
    expect(subsRow()).toBeNull();
  });
});

describe('due date', () => {
  it('is set by a shortcut and cleared', async () => {
    await openFirst();
    await ui.clickText('.presets[aria-label="Due date shortcuts"] .chip-btn', 'Tomorrow');
    expect(ui.$('.due-quick .chip-btn.on')!.textContent).toBe('Tomorrow');
    await ui.click(ui.$('button[aria-label^="No date"]'));
    expect(ui.$('.due-quick .chip-btn.on')).toBeNull();
  });

  it('is set from the calendar', async () => {
    await openFirst();
    await pickDue(ui, '2031-05-04');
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

  it('are added at a picked time, only once Set is pressed', async () => {
    await openFirst();
    expect(ui.$('.rem-picker')).toBeNull();
    await ui.clickText('.presets[aria-label="Remind me"] .chip-btn', 'Pick date & time');
    expect(ui.$('.rem-picker [data-day]')).toBeNull(); // the calendar waits behind the date row
    await unfold(ui, 'when');
    await ui.click(ui.$('.rem-picker [data-hour="9"]'));
    await ui.click(ui.$('.rem-picker [data-minute="30"]'));
    expect(ui.$$('.rem-row')).toHaveLength(0);
    await setReminderAt(ui, '2031-05-04', '09:00');
    expect(ui.$('.rem-section')!.textContent).toMatch(/May 4|2031/);
    expect(ui.$$('.rem-row')).toHaveLength(1);
    expect(ui.$('.rem-picker')).toBeNull(); // closes once set
  });

  it('can repeat daily, weekly on chosen days, and monthly on chosen days', async () => {
    await openFirst();
    await ui.clickText('.presets[aria-label="Remind me"] .chip-btn', 'Pick date & time');
    expect(ui.$('select[aria-label="Repeat this reminder"]')).toBeNull(); // folded until asked for
    await unfold(ui, 'repeat');
    const repeat = () => ui.$<HTMLSelectElement>('select[aria-label="Repeat this reminder"]')!;
    const choose = async (v: string) => {
      repeat().value = v;
      repeat().dispatchEvent(new Event('change', { bubbles: true }));
      await ui.settle();
    };
    await choose('daily');
    expect(ui.$('select[aria-label="Time zone for this reminder"]')).not.toBeNull();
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
    await setReminderAt(ui, '2031-05-04', '09:00');
    expect(ui.$('.rem-row')!.textContent).toMatch(/month|last/i);
    // the repeat belongs to that one reminder: it is not carried to the next
    await ui.clickText('.presets[aria-label="Remind me"] .chip-btn', 'In 1 hour');
    await ui.clickText('.presets[aria-label="Remind me"] .chip-btn', 'Pick date & time');
    await unfold(ui, 'repeat');
    expect(repeat().value).toBe('');
    expect(ui.$('.day-picker')).toBeNull();
    expect(ui.$$('.rem-row')).toHaveLength(2);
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
    expect(ui.$('.place-top')!.textContent).toContain('Groceries'); // opens where it is
    await ui.click(ui.find('button', 'Change list'));
    const picks = ui.$$('.action-list[aria-label="Move to"] button').map((b) => b.textContent!.trim());
    expect(picks).toHaveLength(2); // the other list, and this one (marked) for moving within it
    expect(picks[0]).toContain('Finished');
    expect(picks[1]).toContain('Groceries (this list)');
    await ui.click(ui.find('.action-list[aria-label="Move to"] button', 'Finished'));
    await ui.click(ui.$('.place-first'));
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

describe('a long name', () => {
  it('is in a box that wraps, and stays one line however it is typed or pasted', async () => {
    await openFirst();
    const box = ui.$<HTMLTextAreaElement>('.sheet .sheet-title')!;
    expect(box.tagName).toBe('TEXTAREA');
    const e = ui.app.engine!;
    const task = e.tasks(e.listIds()[0], null)[0].id;
    box.value = '  Book the hall\nfor the party \r\n and pay the deposit  ';
    box.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(e.task(task)!.title).toBe('Book the hall for the party and pay the deposit');
    expect(box.value).toBe('Book the hall for the party and pay the deposit');
    const enter = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
    box.dispatchEvent(enter);
    expect(enter.defaultPrevented).toBe(true); // Enter finishes; it does not start a new line
    box.value = '   ';
    box.dispatchEvent(new Event('change', { bubbles: true }));
    await ui.settle();
    expect(box.value).toBe(e.task(task)!.title); // a name cannot be emptied
  });
});
