// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';
import { pickDue, pickTime, unfold } from './pick';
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
const chip = (text: string) => ui.find('.presets[aria-label="Remind me"] .chip-btn', text) as HTMLButtonElement | null;
/** Tap "On the due day…", optionally change the time, and Add. */
async function dueDay(time?: string): Promise<void> {
  await ui.click(chip('On the due day'));
  if (time !== undefined) await pickTime(ui, time, '.due-day-row');
  await ui.click(ui.$('.due-day-row .rem-set'));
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
    expect(ui.$('.presets[aria-label="Remind me"]')).not.toBeNull();
    expect(ui.$('.presets[aria-label="Due date shortcuts"]')).not.toBeNull();
  });

  it('has one Repeat for the task; the reminder\'s own repeat and time zone wait inside the picker', async () => {
    await open();
    expect(ui.$$('select[aria-label="Repeat"]')).toHaveLength(1); // the row is the dropdown: nothing to open first
    expect(ui.text()).not.toContain('Time zone');
    expect(ui.$('select[aria-label="Repeat this reminder"]')).toBeNull();
    await ui.click(chip('Pick date & time'));
    await unfold(ui, 'repeat');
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
    await ui.click(chip('In 1 hour'));
    expect(ui.text()).toContain('Reminders move with a repeating task');
  });

  it('Pick date & time opens the picker, and closes it again', async () => {
    await open();
    expect(ui.$('.rem-picker')).toBeNull();
    await ui.click(chip('Pick date & time'));
    expect(ui.$('.rem-picker')).not.toBeNull();
    expect(chip('Pick date & time')!.getAttribute('aria-expanded')).toBe('true');
    await ui.click(chip('Pick date & time'));
    expect(ui.$('.rem-picker')).toBeNull();
  });

  it('offers the quick times, and keeps the less common ones in the picker', async () => {
    await open();
    const labels = ui.$$('.presets[aria-label="Remind me"] .chip-btn').map((b) => b.textContent!.trim());
    expect(labels).toContain('In 1 hour');
    expect(labels).toContain('Tomorrow 9 AM');
    expect(labels).toContain('On the due day…');
    expect(labels[labels.length - 1]).toBe('Pick date & time…');
    expect(labels).not.toContain('In 5 minutes');
    await ui.click(chip('Pick date & time'));
    const other = ui.$$('.presets[aria-label="Other times"] .chip-btn').map((b) => b.textContent!.trim());
    expect(other).toContain('In 5 minutes');
    expect(other).not.toContain('In 1 hour'); // not listed twice
  });
});

describe('picking a date', () => {
  it('opens ToDone\'s own calendar, not the phone\'s', async () => {
    await open({ due: null });
    expect(ui.$('.date-chips .cal')).toBeNull();
    await ui.clickText('.due-quick .chip-btn', 'Pick date…');
    expect(ui.$('.date-chips .cal')).not.toBeNull();
    expect(ui.$('.pick-date')!.getAttribute('aria-expanded')).toBe('true');
    expect(ui.$('input[type="date"]')).toBeNull();
    await ui.click(ui.$('.pick-date'));
    expect(ui.$('.date-chips .cal')).toBeNull();
  });

  it('sets the date, shows it as its own chip with the day filled in when reopened, and clears with No date', async () => {
    const { e, id } = await open({ due: null });
    await pickDue(ui, '2031-05-04');
    expect(e.task(id)!.due).toBe('2031-05-04');
    expect(ui.$('.date-chips .cal')).toBeNull(); // one tap on a day is enough
    expect(ui.$('.custom-due')!.textContent).toMatch(/May 4|2031/);
    await ui.click(ui.$('.custom-due'));
    expect(ui.$('.date-chips [data-day="2031-05-04"]')!.getAttribute('aria-pressed')).toBe('true');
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
    const b = chip('On the due day')!;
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
    expect(chip('On the due day')!.disabled).toBe(true);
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
    await ui.click(chip('In 1 hour'));
    expect(e.reminderEntries(TASK)).toHaveLength(1);
    await dueDay();
    expect(e.reminderEntries(TASK).map((r) => r.onDue).sort()).toEqual(['', '07:00']);
  });
});

describe('On the due day at a time you choose', () => {
  it('tapping the chip opens a time row that starts at the morning time, and Set adds it (7 PM, every week)', async () => {
    const { e, id } = await open({ morning: '07:00', due: '2031-05-04' });
    expect(ui.$('.due-day-row')).toBeNull(); // not shown until asked for
    await ui.click(chip('On the due day'));
    expect(chip('On the due day')!.getAttribute('aria-expanded')).toBe('true');
    expect(ui.$('.due-day-row [data-hour="7"]')!.getAttribute('aria-pressed')).toBe('true');
    expect(ui.find('.due-day-row .ampm .pick', 'AM')!.getAttribute('aria-pressed')).toBe('true');
    expect(e.reminderEntries(id)).toHaveLength(0); // nothing added until Set
    await pickTime(ui, '19:00', '.due-day-row');
    await ui.click(ui.$('.due-day-row .rem-set'));
    const [r] = e.reminderEntries(id);
    expect(r.onDue).toBe('19:00');
    expect(r.at).toBe(dueAt('2031-05-04', '19:00'));
    expect(ui.text()).toContain('7:00');
    expect(ui.$('.due-day-row')).toBeNull(); // the row closes
    // weekly task: ticking it carries the 7 PM reminder to next week
    e.setRepeat(id, 'weekly', 1, [0], ui.app.today());
    e.setDue(id, '2031-05-04');
    ui.app.toggleDone(id, true);
    await ui.settle();
    expect(e.reminderEntries(id)[0].at).toBe(dueAt(e.task(id)!.due!, '19:00'));
  });

  it('can be closed again without adding anything', async () => {
    const { e, id } = await open({ due: '2031-05-04' });
    await ui.click(chip('On the due day'));
    await ui.click(chip('On the due day'));
    expect(ui.$('.due-day-row')).toBeNull();
    expect(e.reminderEntries(id)).toHaveLength(0);
  });

  it('is unavailable without a date, saying why, and starts at the morning time', async () => {
    const { e, id } = await open({ due: null });
    expect(chip('On the due day')!.disabled).toBe(true);
    expect(chip('On the due day')!.textContent).toContain('needs a due date');
    await ui.clickText('.due-quick .chip-btn', 'Tomorrow');
    await dueDay();
    expect(e.reminderEntries(id).map((r) => r.onDue)).toEqual(['07:00']);
  });
});

describe('the buttons that open things look like buttons', () => {
  it('Pick date & time is drawn like the other reminder choices, not dashed and dimmed as if it were off', async () => {
    await open();
    const custom = ui.find('.presets[aria-label="Remind me"] .chip-btn', 'Pick date & time')!;
    expect(custom.classList.contains('ghost')).toBe(false);
    expect(custom.hasAttribute('disabled')).toBe(false);
    await ui.click(custom);
    expect(custom.classList.contains('on')).toBe(true); // and shows it is open
  });
});
