// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';
import { closePopup, openRemind, openRepeat, pickDue, pickTime, remind, whenItem } from './pick';
import { dueAt } from '../../src/lib/when';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

const setField = async (sel: string, value: string, event = 'change') => {
  const el = ui.$<HTMLInputElement>(sel)!;
  el.value = value;
  el.dispatchEvent(new Event(event, { bubbles: true }));
  await ui.settle();
};
const tomorrow = () => new Date(Date.now() + 86_400_000 * 3).toISOString().slice(0, 10);

/** One task, "Garbage", with its details open. */
async function open(opts: { due?: string | null; settings?: 'ok' | 'fail'; morning?: string; before?: () => void } = {}) {
  ui = await boot({
    before: opts.before,
    setup: (server) => {
      server.on('/api/settings', () =>
        opts.settings === 'fail'
          ? { status: 500, json: { error: 'down' } }
          : { json: { pushEnabled: true, quietStart: '', quietEnd: '', tz: '', snoozeMinutes: 10, nagOff: false, nagMinutes: 60, digestEnabled: true, digestTime: opts.morning ?? '07:00' } },
      );
    },
  });
  await ui.add('New list name', 'Home');
  await ui.add('New task', 'Garbage');
  const e = ui.app.engine!;
  const id = e.tasks(e.listIds()[0], null)[0].id;
  if (opts.due !== null) e.setDue(id, opts.due ?? tomorrow());
  await ui.settle();
  await ui.openDetails(ui.$('li.task'));
  expect(ui.$('.sheet')).not.toBeNull();
  return { e, id };
}
/** A line of the reminder popup, opening it first. */
const chip = async (text: string) => {
  await openRemind(ui);
  return whenItem(ui, text);
};
/** Tap "On the due day…", optionally change the time, and Add. */
async function dueDay(time?: string): Promise<void> {
  await remind(ui, 'On the due day');
  if (time !== undefined) await pickTime(ui, time, '.rem-popup');
  await ui.click(ui.$('.rem-popup .rem-set'));
}
const hhmm = (iso: string) => {
  const d = new Date(iso);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
};

describe('the layout', () => {
  it('shows due, repeat and reminders at once, with nothing folded away that matters', async () => {
    await open({ due: null });
    expect(ui.$('.when-head')).toBeNull(); // no "Date, repeat & reminders" accordion
    const heads = ui.$$('.when-section h2').map((h) => h.textContent!.trim());
    expect(heads).toEqual(['Due', 'Reminders']);
    expect(ui.text()).toContain('No reminders yet');
    expect(ui.$('.add-reminder')).not.toBeNull();
    expect(ui.$('.presets[aria-label="Due date shortcuts"]')).not.toBeNull();
  });

  it('has one Repeat for the task; the reminder\'s own repeat and time zone wait inside the picker', async () => {
    await open();
    expect(ui.$$('select[aria-label="Repeat"]')).toHaveLength(1); // the row is the dropdown: nothing to open first
    expect(ui.text()).not.toContain('Time zone');
    expect(ui.$('select[aria-label="Repeat this reminder"]')).toBeNull();
    await remind(ui, 'Pick date & time');
    await openRepeat(ui);
    expect(ui.$$('select[aria-label="Repeat"]')).toHaveLength(1);
    expect(ui.$('select[aria-label="Repeat this reminder"]')).not.toBeNull();
    expect(ui.$('.repeat-more:not(.rem-picker *)')).toBeNull(); // a task that does not repeat has no second dropdown under its Repeat
  });

  it('Repeat is one dropdown: it reads Never, and what it repeats on appears below it once it does', async () => {
    const { e, id } = await open();
    const select = () => ui.$<HTMLSelectElement>('.repeat-row select')!;
    expect(select().selectedOptions[0].textContent).toBe('Never');
    expect(ui.$('.repeat-more:not(.rem-picker *)')).toBeNull();
    e.setRepeat(id, 'weekly', 1, [1], ui.app.today());
    await ui.settle();
    expect(select().value).toBe('weekly');
    expect(ui.$('.repeat-more:not(.rem-picker *)')!.textContent).toContain('Every Mon'); // shown, not hidden behind another tap
    expect(ui.$$('.repeat-row select')).toHaveLength(1);
    e.setRepeat(id, '', 1, [], ui.app.today());
    await ui.settle();
    expect(ui.$('.repeat-more:not(.rem-picker *)')).toBeNull();
  });

  it('lets a repeat end: the Until date is set from the sheet, shown in words, and cleared again', async () => {
    const { e, id } = await open();
    expect(ui.$('button[aria-label="Repeat until"]')).toBeNull(); // nothing to end until it repeats
    e.setRepeat(id, 'daily', 1, [], ui.app.today());
    await ui.settle();
    const button = () => ui.$<HTMLButtonElement>('button[aria-label="Repeat until"]')!;
    expect(button().textContent).toContain('Pick date');
    expect(ui.$('.repeat-more:not(.rem-picker *)')!.textContent).not.toContain('until');
    await ui.click(button());
    expect(ui.app.datePick?.title).toBe('Repeat until'); // the app's own calendar, not the phone's
    ui.app.datePick!.onpick('2999-12-31');
    await ui.settle();
    expect(e.task(id)!.repeatUntil).toBe('2999-12-31');
    expect(ui.$('.repeat-more:not(.rem-picker *)')!.textContent).toContain('Every day, until Dec 31, 2999');
    await ui.clickText('.repeat-more .chip-btn', 'Never ends');
    expect(e.task(id)!.repeatUntil).toBeNull();
    expect(button().textContent).toContain('Pick date');
  });

  it('says what Repeat needs when there is no date, and turns on once there is one', async () => {
    const { e, id } = await open({ due: null });
    const select = () => ui.$<HTMLSelectElement>('.repeat-row select')!;
    expect(select().disabled).toBe(true);
    expect(select().selectedOptions[0].textContent).toBe('Needs a date');
    await ui.clickText('.due-quick .chip-btn', 'Tomorrow');
    expect(select().disabled).toBe(false);
    expect(select().selectedOptions[0].textContent).toBe('Never');
    expect(e.task(id)!.due).not.toBeNull();
  });

  it('a repeating task with no date can still be opened, so its repeat can be turned off', async () => {
    const { e, id } = await open();
    e.setRepeat(id, 'daily', 1, [], ui.app.today());
    e.setDue(id, null);
    await ui.settle();
    expect(ui.$<HTMLSelectElement>('.repeat-row select')!.disabled).toBe(false);
  });

  it('explains that reminders follow a repeating task, only when that is true', async () => {
    const { e, id } = await open();
    expect(ui.text()).not.toContain('Reminders move with a repeating task');
    e.setRepeat(id, 'daily', 1, [], ui.app.today());
    await ui.settle();
    expect(ui.text()).not.toContain('Reminders move with a repeating task'); // no reminders yet: nothing to explain
    await remind(ui, 'In 1 hour');
    expect(ui.text()).toContain('Reminders move with a repeating task');
  });

  it('Add reminder opens a popup, and its ✕ closes it', async () => {
    await open();
    expect(ui.$('.rem-popup')).toBeNull();
    await openRemind(ui);
    expect(ui.$('.sheet.popup .rem-popup')).not.toBeNull();
    await closePopup(ui);
    expect(ui.$('.rem-popup')).toBeNull();
  });

  it('offers a short list of one-tap times, ending with any other', async () => {
    await open();
    await openRemind(ui);
    const labels = ui.$$('.rem-popup .when-item > span:first-child').map((b) => b.textContent!.trim());
    expect(labels).toContain('In 1 hour');
    expect(labels).toContain('Tomorrow morning');
    // On a Sunday next Monday IS tomorrow, and the popup does not offer the same minute twice.
    if (new Date().getDay() !== 0) expect(labels).toContain('Next week');
    else expect(labels).not.toContain('Next week');
    expect(labels).toContain('On the due day…');
    expect(labels[labels.length - 1]).toBe('Pick date & time…');
    expect(labels).not.toContain('In 5 minutes');
    expect(labels.length).toBeLessThanOrEqual(8);
  });
});

describe('picking a date', () => {
  it('opens ToDone\'s own calendar in a popup, not the phone\'s', async () => {
    await open({ due: null });
    expect(ui.$('.cal')).toBeNull();
    await ui.clickText('.due-quick .chip-btn', 'Pick date…');
    expect(ui.$('.sheet.popup .cal')).not.toBeNull();
    expect(ui.$('.date-chips .cal')).toBeNull(); // nothing grows inside the task
    expect(ui.$('input[type="date"]')).toBeNull();
    await closePopup(ui);
    expect(ui.$('.cal')).toBeNull();
  });

  it('sets the date, shows it as its own chip with the day filled in when reopened, and clears with No date', async () => {
    const { e, id } = await open({ due: null });
    await pickDue(ui, '2031-05-04');
    expect(e.task(id)!.due).toBe('2031-05-04');
    expect(ui.$('.cal')).toBeNull(); // one tap on a day is enough
    expect(ui.$('.custom-due')!.textContent).toMatch(/May 4|2031/);
    await ui.click(ui.$('.custom-due'));
    expect(ui.$('.sheet.popup [data-day="2031-05-04"]')!.getAttribute('aria-pressed')).toBe('true');
    await closePopup(ui);
    await ui.clickText('.due-quick .chip-btn', 'No date');
    expect(e.task(id)!.due).toBeNull();
    expect(ui.$('.custom-due')).toBeNull();
  });

  it('a shortcut date does not also show a custom chip', async () => {
    await open({ due: null });
    await ui.clickText('.due-quick .chip-btn', 'Today');
    expect(ui.$('.custom-due')).toBeNull();
    expect(ui.$('.pick-date')!.textContent).toBe('Pick date…');
  });

  it('allows a day that has gone by, unlike a reminder', async () => {
    const { e, id } = await open({ due: null });
    await pickDue(ui, '2020-01-02');
    expect(e.task(id)!.due).toBe('2020-01-02');
  });
});

describe('On the due day', () => {
  it('is unavailable without a date, and says why', async () => {
    await open({ due: null });
    const b = (await chip('On the due day'))!;
    expect(b.disabled).toBe(true);
    expect(b.title).toContain('due date');
  });

  it('uses the morning summary time from the person\'s settings', async () => {
    const { e, id } = await open({ morning: '08:15', due: '2031-05-04' });
    await dueDay();
    const [r] = e.reminderEntries(id);
    expect(r.onDue).toBe('08:15');
    expect(r.at).toBe(dueAt('2031-05-04', '08:15'));
    expect(hhmm(r.at!)).toBe('08:15');
    expect(ui.$('.rem-row')!.textContent).toContain('on the due day');
    expect(ui.text()).toContain('Reminder set');
    expect(ui.text()).toContain('8:15');
  });

  it('is 7:00 when the settings cannot be reached and nothing is remembered', async () => {
    const { e, id } = await open({ settings: 'fail', due: '2031-05-04' });
    await dueDay();
    expect(e.reminderEntries(id)[0].onDue).toBe('07:00');
  });

  it('falls back to the last time this device saw when the settings cannot be reached', async () => {
    const { e, id } = await open({ settings: 'fail', due: '2031-05-04', before: () => localStorage.setItem('todone.morning', '06:30') });
    await dueDay();
    expect(e.reminderEntries(id)[0].onDue).toBe('06:30');
  });

  it('remembers the time it was told, for next time offline', async () => {
    await open({ morning: '09:40' });
    expect(localStorage.getItem('todone.morning')).toBe('09:40');
  });

  it('Undo in the message removes it', async () => {
    const { e, id } = await open({ due: '2031-05-04' });
    await dueDay();
    expect(e.reminderEntries(id)).toHaveLength(1);
    await ui.click(ui.find('button', 'Undo'));
    expect(e.reminderEntries(id)).toHaveLength(0);
    expect(ui.text()).toContain('No reminders yet');
  });

  it('follows the date: clearing it shows the reminder waiting, a new date brings it back', async () => {
    const { e, id } = await open({ due: '2031-05-04' });
    await dueDay();
    await ui.clickText('.due-quick .chip-btn', 'No date');
    expect(ui.$('.rem-row')!.textContent).toContain('waiting for a due date');
    expect((await chip('On the due day'))!.disabled).toBe(true);
    await closePopup(ui);
    expect(e.reminderCount(id)).toBe(0);
    await ui.clickText('.due-quick .chip-btn', 'Today');
    expect(ui.$('.rem-row')!.textContent).toContain('on the due day');
    expect(ui.$('.rem-row')!.textContent).not.toContain('waiting');
    expect(e.reminderEntries(id)[0].at).toBe(dueAt(ui.app.today(), '07:00'));
  });

  it('can be removed like any other reminder, including while it waits', async () => {
    await open({ due: '2031-05-04' });
    await dueDay();
    await ui.clickText('.due-quick .chip-btn', 'No date');
    await ui.click(ui.$('.rem-row button[aria-label^="Remove the reminder"]'));
    expect(ui.$$('.rem-row')).toHaveLength(0);
  });
});

describe('after ticking a repeating task', () => {
  it('the message says the reminder moved, and Undo puts everything back', async () => {
    const { e, id } = await open();
    const today = ui.app.today();
    e.setDue(id, today);
    e.setRepeat(id, 'weekly', 1, [new Date().getDay()], today);
    e.addDueReminder(id, '07:00');
    await ui.settle();
    ui.app.toggleDone(id, true);
    await ui.settle();
    expect(ui.text()).toContain('reminder moved');
    const next = e.task(id)!.due!;
    expect(next > today).toBe(true);
    expect(e.reminderEntries(id)[0].at).toBe(dueAt(next, '07:00'));
    await ui.click(ui.find('button', 'Undo'));
    expect(e.task(id)!.due).toBe(today);
    expect(e.reminderEntries(id)[0].at).toBe(dueAt(today, '07:00'));
  });

  it('says nothing about reminders when there were none to move', async () => {
    const { e, id } = await open();
    const today = ui.app.today();
    e.setRepeat(id, 'daily', 1, [], today);
    await ui.settle();
    ui.app.toggleDone(id, true);
    await ui.settle();
    expect(ui.text()).toContain('Done. Next:');
    expect(ui.text()).not.toContain('reminder moved');
  });
});

describe('someone who can only view the list', () => {
  const stamp = '0000000000001-0000-srv';
  async function viewer() {
    const LIST = '33333333-3333-4333-8333-333333333399';
    const TASK = '44444444-4444-4444-8444-444444444499';
    const OWNER = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbb01';
    const ME = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbb02';
    ui = await boot({ user: { id: ME, username: 'sam', displayName: 'Sam' } });
    const field = (v: unknown) => ({ value: v, stamp });
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: LIST, owner: { userId: OWNER, username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 1, members: [{ userId: ME, username: 'sam', displayName: 'Sam', role: 'viewer' }] }],
        entities: [
          { type: 'list', id: LIST, listId: LIST, rev: 1, fields: { name: field('Chores') } },
          { type: 'task', id: TASK, listId: LIST, rev: 1, fields: { list_id: field(LIST), parent_id: field(null), title: field('Bins'), position: field('Va'), due_date: field('2031-05-04') } },
        ],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${LIST}`);
    await ui.openDetails(ui.$('li.task'));
    return { e: ui.app.engine!, TASK };
  }

  it('sees the date but cannot change it or the repeat, and can still remind themselves', async () => {
    const { e, TASK } = await viewer();
    expect(ui.$('.due-quick')).toBeNull();
    expect(ui.text()).toContain('Due ');
    expect(ui.$<HTMLSelectElement>('.repeat-row select')!.disabled).toBe(true);
    await remind(ui, 'In 1 hour');
    expect(e.reminderEntries(TASK)).toHaveLength(1);
    await dueDay();
    expect(e.reminderEntries(TASK).map((r) => r.onDue).sort()).toEqual(['', '07:00']);
  });
});

describe('On the due day at a time you choose', () => {
  it('choosing it shows a time that starts at the morning time, and Set adds it (7 PM, every week)', async () => {
    const { e, id } = await open({ morning: '07:00', due: '2031-05-04' });
    await remind(ui, 'On the due day');
    expect(ui.$('.rem-popup [data-hour="7"]')!.getAttribute('aria-pressed')).toBe('true');
    expect(ui.find('.rem-popup .ampm .pick', 'AM')!.getAttribute('aria-pressed')).toBe('true');
    expect(e.reminderEntries(id)).toHaveLength(0); // nothing added until Set
    await pickTime(ui, '19:00', '.rem-popup');
    await ui.click(ui.$('.rem-popup .rem-set'));
    const [r] = e.reminderEntries(id);
    expect(r.onDue).toBe('19:00');
    expect(r.at).toBe(dueAt('2031-05-04', '19:00'));
    expect(ui.text()).toContain('7:00');
    expect(ui.$('.rem-popup')).toBeNull(); // the row closes
    // weekly task: ticking it carries the 7 PM reminder to next week
    e.setRepeat(id, 'weekly', 1, [0], ui.app.today());
    e.setDue(id, '2031-05-04');
    ui.app.toggleDone(id, true);
    await ui.settle();
    expect(e.reminderEntries(id)[0].at).toBe(dueAt(e.task(id)!.due!, '19:00'));
  });

  it('can be closed again without adding anything', async () => {
    const { e, id } = await open({ due: '2031-05-04' });
    await remind(ui, 'On the due day');
    await closePopup(ui);
    expect(ui.$('.rem-popup')).toBeNull();
    expect(e.reminderEntries(id)).toHaveLength(0);
  });

  it('is unavailable without a date, saying why, and starts at the morning time', async () => {
    const { e, id } = await open({ due: null });
    expect((await chip('On the due day'))!.disabled).toBe(true);
    expect((await chip('On the due day'))!.textContent).toContain('needs a due date');
    await closePopup(ui);
    await ui.clickText('.due-quick .chip-btn', 'Tomorrow');
    await dueDay();
    expect(e.reminderEntries(id).map((r) => r.onDue)).toEqual(['07:00']);
  });
});

describe('the buttons that open things look like buttons', () => {
  it('Add reminder is drawn like a button, not dashed and dimmed as if it were off', async () => {
    await open();
    const add = ui.$('.add-reminder')!;
    expect(add.classList.contains('chip-btn')).toBe(true);
    expect(add.classList.contains('ghost')).toBe(false);
    expect(add.hasAttribute('disabled')).toBe(false);
    expect(add.getAttribute('aria-haspopup')).toBe('dialog');
  });
});

describe('ticking a repeating task', () => {
  it('leaves its box empty: the task is open again, due on its next date', async () => {
    const { e, id } = await open();
    e.setRepeat(id, 'daily', 1, [], ui.app.today());
    e.setDue(id, ui.app.today());
    await ui.settle();
    await ui.go('#/l/' + e.task(id)!.listId);
    const box = () => ui.$<HTMLInputElement>('li.task input.check')!;
    expect(box().checked).toBe(false);
    box().click(); // the browser ticks the box itself, as a person's tap does
    await ui.settle();
    expect(e.task(id)!.completed).toBe(false);
    expect(e.task(id)!.due).not.toBe(ui.app.today());
    expect(box().checked).toBe(false); // not left looking done
  });
});

describe('a repeat that ends, in the list', () => {
  const chip = () => ui.$$('li.task .chip-s').map((c) => c.textContent!.trim()).find((t) => t.startsWith('↻'));
  it('says "last one" on its last turn and on no other', async () => {
    const { e, id } = await open();
    const today = ui.app.today();
    e.setDue(id, today);
    e.setRepeat(id, 'daily', 1, [], today);
    await ui.go('#/l/' + e.task(id)!.listId);
    expect(chip()).toBe('↻ Today'); // never ends: nothing said
    const day = (n: number) => new Date(Date.parse(today + 'T00:00:00Z') + n * 86_400_000).toISOString().slice(0, 10);
    e.setRepeatUntil(id, day(3));
    await ui.settle();
    expect(chip()).toBe('↻ Today'); // days to go: nothing said
    e.setRepeatUntil(id, day(1));
    await ui.settle();
    expect(chip()).toBe('↻ Today'); // one more turn after this: nothing said
    e.setRepeatUntil(id, today);
    await ui.settle();
    expect(chip()).toBe('↻ Today · last one'); // ticking it now finishes it
  });
});
