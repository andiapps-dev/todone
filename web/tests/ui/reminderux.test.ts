// @vitest-environment jsdom
// The reminder improvements: nothing saved until asked, no duplicates, changing one, and "Remind me" on a task's menu.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { dueAt } from '../../src/lib/when';
import { boot } from './harness';
import { closePopup, openRemind, openRepeat, pickDay, pickTime, remind, setReminderAt, whenItem } from './pick';

vi.setConfig({ testTimeout: 30_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function task(due: string | null = null) {
  ui = await boot();
  await ui.add('New list name', 'Home');
  await ui.add('New task', 'Dentist');
  const e = ui.app.engine!;
  const id = e.tasks(e.listIds()[0], null)[0].id;
  if (due) e.setDue(id, due);
  await ui.settle();
  return { e, id };
}
async function opened(due: string | null = null) {
  const t = await task(due);
  await ui.openDetails(ui.$('li.task'));
  return t;
}
async function menu() {
  ui.$('li.task .task-line')!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
  await ui.settle();
  await ui.clickText('.action-list button', 'Remind me');
}
const edit = () => ui.click(ui.$('.rem-row .rem-text'));

describe('the picker', () => {
  it('fills in what is chosen, says what it will set, and saves nothing before the button', async () => {
    const { e, id } = await opened();
    await remind(ui, 'Pick date & time');
    await setReminderAt(ui, '2031-05-04', '15:45');
    expect(e.reminderEntries(id).map((r) => r.at)).toEqual([dueAt('2031-05-04', '15:45')]);
    await edit();
    expect(ui.$('.rem-popup [data-day="2031-05-04"]')!.getAttribute('aria-pressed')).toBe('true');
    expect(ui.$('.rem-popup [data-hour="3"]')!.classList.contains('on')).toBe(true);
    expect(ui.find('.rem-popup .ampm .pick', 'PM')!.classList.contains('on')).toBe(true);
    expect(ui.find('.rem-popup .ampm .pick', 'AM')!.classList.contains('on')).toBe(false);
    expect(ui.$('.rem-summary')!.textContent).toContain('3:45');
  });

  it('will not set a time that has passed, and says so', async () => {
    await opened();
    await remind(ui, 'Pick date & time');
    const today = ui.app.today();
    await ui.click(ui.$(`.rem-picker [data-day="${today}"]`));
    await pickTime(ui, '00:00');
    expect(ui.$('.rem-summary')!.textContent).toContain('already passed');
    expect(ui.$<HTMLButtonElement>('.rem-set')!.disabled).toBe(true);
    expect(ui.$<HTMLButtonElement>('.rem-picker [aria-label="Previous month"]')!.disabled).toBe(true);
  });
});

describe('the same reminder twice', () => {
  it('is not added from a quick time or the picker, and the person is told', async () => {
    const { e, id } = await opened();
    await remind(ui, 'Tomorrow morning');
    await remind(ui, 'Tomorrow morning');
    expect(e.reminderEntries(id)).toHaveLength(1);
    expect(ui.$('.toast')!.textContent).toContain('Already set');
  });

  it('nor on the due day', async () => {
    const { e, id } = await opened('2031-05-04');
    for (let i = 0; i < 2; i++) {
      await remind(ui, 'On the due day');
      await ui.click(ui.$('.rem-popup .rem-set'));
    }
    expect(e.reminderEntries(id)).toHaveLength(1);
  });
});

describe('changing a reminder', () => {
  it('replaces it with the new time, and Undo puts the old one back', async () => {
    const { e, id } = await opened();
    await remind(ui, 'Pick date & time');
    await setReminderAt(ui, '2031-05-04', '09:00');
    await edit();
    await setReminderAt(ui, '2031-05-06', '17:30');
    expect(e.reminderEntries(id).map((r) => r.at)).toEqual([dueAt('2031-05-06', '17:30')]);
    expect(ui.$('.toast')!.textContent).toContain('Reminder changed');
    await ui.clickText('.toast button', 'Undo');
    expect(e.reminderEntries(id).map((r) => r.at)).toEqual([dueAt('2031-05-04', '09:00')]);
  });

  it('keeps one that follows the due date following it', async () => {
    const { e, id } = await opened('2031-05-04');
    await remind(ui, 'On the due day');
    await ui.click(ui.$('.rem-popup .rem-set'));
    await edit();
    await pickTime(ui, '18:00', '.rem-popup');
    await ui.click(ui.$('.rem-popup .rem-set'));
    expect(e.reminderEntries(id).map((r) => r.onDue)).toEqual(['18:00']);
  });

  it('closing the popup changes nothing', async () => {
    const { e, id } = await opened();
    await remind(ui, 'In 1 hour');
    const before = e.reminderEntries(id)[0].at;
    await edit();
    await closePopup(ui);
    expect(ui.$('.rem-popup')).toBeNull();
    expect(e.reminderEntries(id)[0].at).toBe(before);
  });
});

describe('Remind me on a task\'s menu', () => {
  it('sets a quick time in two taps', async () => {
    const { e, id } = await task();
    await menu();
    await ui.click(whenItem(ui, 'Tomorrow morning'));
    expect(e.reminderEntries(id)).toHaveLength(1);
    expect(ui.$('.actions')).toBeNull(); // the menu goes away
    expect(ui.$('.toast')!.textContent).toContain('Reminder set');
  });

  it('or any time from the same picker', async () => {
    const { e, id } = await task();
    await menu();
    await ui.click(whenItem(ui, 'Pick date & time'));
    await setReminderAt(ui, '2031-05-04', '08:15');
    expect(e.reminderEntries(id).map((r) => r.at)).toEqual([dueAt('2031-05-04', '08:15')]);
    expect(ui.$('.actions')).toBeNull();
  });
});

describe('the popup', () => {
  it('leaves the task as it was, and shows the calendar only when asked for', async () => {
    await opened();
    const before = ui.$('.rem-section')!.innerHTML;
    await openRemind(ui);
    expect(ui.$('.sheet.popup')!.getAttribute('aria-modal')).toBe('true');
    expect(ui.$('.rem-section')!.innerHTML).toBe(before); // nothing was put inside the task
    expect(ui.$('.rem-popup [data-day]')).toBeNull();
    await ui.click(whenItem(ui, 'Pick date & time'));
    expect(ui.$('.rem-popup [data-day]')).not.toBeNull();
    expect(ui.$('.rem-popup [data-hour]')).toBeNull(); // hour buttons wait behind "Other…"
    expect(ui.$('select[aria-label="Repeat this reminder"]')).toBeNull();
    await pickDay(ui, '2031-05-04'); // a day to come, so 3 PM has not passed whenever this runs
    await ui.click(ui.find('.rem-popup .time-chips .chip-btn', '3:00 PM'));
    expect(ui.$('.rem-summary')!.textContent).toContain('3:00');
    await ui.click(ui.$('.rem-popup .other-time'));
    expect(ui.$('.rem-popup [data-hour]')).not.toBeNull();
    await openRepeat(ui);
    expect(ui.$('select[aria-label="Repeat this reminder"]')).not.toBeNull();
    await ui.click(ui.$('.rem-popup [aria-label="Back"]'));
    expect(whenItem(ui, 'Tomorrow morning')).not.toBeNull();
  });

  it('closes on Escape without closing the task behind it', async () => {
    await opened();
    await openRemind(ui);
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
    await ui.settle();
    expect(ui.$('.rem-popup')).toBeNull();
    expect(ui.$('.add-reminder')).not.toBeNull();
  });
});

describe('removing a reminder', () => {
  it('uses a trash can, not an ✕, so it cannot be mistaken for closing the row', async () => {
    await opened();
    await remind(ui, 'Tomorrow morning');
    const btn = ui.$('.rem-row button[aria-label^="Remove the reminder"]')!;
    expect(btn.textContent!.trim()).not.toBe('✕');
    expect(btn.querySelector('svg')).not.toBeNull();
  });
});
