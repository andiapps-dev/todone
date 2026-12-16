// @vitest-environment jsdom
// The reminder improvements: nothing saved until asked, no duplicates, changing one, and "Remind me" on a task's menu.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { dueAt } from '../../src/lib/when';
import { boot } from './harness';
import { pickTime, setReminderAt, unfold } from './pick';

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
const chip = (text: string) => ui.find('.presets[aria-label="Remind me"] .chip-btn', text);
const edit = () => ui.click(ui.$('.rem-row .rem-text'));

describe('the picker', () => {
  it('fills in what is chosen, says what it will set, and saves nothing before the button', async () => {
    const { e, id } = await opened();
    await ui.click(chip('Pick date & time'));
    await setReminderAt(ui, '2031-05-04', '15:45');
    expect(e.reminderEntries(id).map((r) => r.at)).toEqual([dueAt('2031-05-04', '15:45')]);
    await edit();
    expect(ui.$('.rem-editor [data-day="2031-05-04"]')!.getAttribute('aria-pressed')).toBe('true');
    expect(ui.$('.rem-editor [data-hour="3"]')!.classList.contains('on')).toBe(true);
    expect(ui.find('.rem-editor .ampm .pick', 'PM')!.classList.contains('on')).toBe(true);
    expect(ui.find('.rem-editor .ampm .pick', 'AM')!.classList.contains('on')).toBe(false);
    expect(ui.$('.rem-summary')!.textContent).toContain('3:45');
  });

  it('will not set a time that has passed, and says so', async () => {
    await opened();
    await ui.click(chip('Pick date & time'));
    const today = ui.app.today();
    await unfold(ui, 'when');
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
    await ui.click(chip('Tomorrow 9 AM'));
    await ui.click(chip('Tomorrow 9 AM'));
    expect(e.reminderEntries(id)).toHaveLength(1);
    expect(ui.$('.toast')!.textContent).toContain('Already set');
  });

  it('nor on the due day', async () => {
    const { e, id } = await opened('2031-05-04');
    for (let i = 0; i < 2; i++) {
      await ui.click(chip('On the due day'));
      await ui.click(ui.$('.due-day-row .rem-set'));
    }
    expect(e.reminderEntries(id)).toHaveLength(1);
  });
});

describe('changing a reminder', () => {
  it('replaces it with the new time, and Undo puts the old one back', async () => {
    const { e, id } = await opened();
    await ui.click(chip('Pick date & time'));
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
    await ui.click(chip('On the due day'));
    await ui.click(ui.$('.due-day-row .rem-set'));
    await edit();
    await pickTime(ui, '18:00', '.rem-editor');
    await ui.click(ui.$('.rem-editor .rem-set'));
    expect(e.reminderEntries(id).map((r) => r.onDue)).toEqual(['18:00']);
  });

  it('tapping it again closes it without changing anything', async () => {
    const { e, id } = await opened();
    await ui.click(chip('In 1 hour'));
    const before = e.reminderEntries(id)[0].at;
    await edit();
    await edit();
    expect(ui.$('.rem-editor')).toBeNull();
    expect(e.reminderEntries(id)[0].at).toBe(before);
  });
});

describe('Remind me on a task\'s menu', () => {
  it('sets a quick time in two taps', async () => {
    const { e, id } = await task();
    await menu();
    await ui.click(chip('Tomorrow 9 AM'));
    expect(e.reminderEntries(id)).toHaveLength(1);
    expect(ui.$('.actions')).toBeNull(); // the menu goes away
    expect(ui.$('.toast')!.textContent).toContain('Reminder set');
  });

  it('or any time from the same picker', async () => {
    const { e, id } = await task();
    await menu();
    await ui.click(chip('Pick date & time'));
    await setReminderAt(ui, '2031-05-04', '08:15');
    expect(e.reminderEntries(id).map((r) => r.at)).toEqual([dueAt('2031-05-04', '08:15')]);
    expect(ui.$('.actions')).toBeNull();
  });
});

describe('the picker keeps the page short', () => {
  it('shows the chosen time on one row, with the calendar and repeat folded until asked for', async () => {
    await opened();
    await ui.click(chip('Pick date & time'));
    expect(ui.$('.rem-picker [data-fold="when"]')!.textContent).toMatch(/\d/); // says what will be set
    expect(ui.$('.rem-picker [data-day]')).toBeNull();
    expect(ui.$('.rem-picker [data-hour]')).toBeNull();
    expect(ui.$('select[aria-label="Repeat this reminder"]')).toBeNull();
    expect(ui.$('.rem-set')).not.toBeNull(); // the button is always there
    await unfold(ui, 'when');
    expect(ui.$('.rem-picker [data-day]')).not.toBeNull();
    expect(ui.$('.rem-picker [data-hour]')).not.toBeNull();
    await unfold(ui, 'repeat');
    expect(ui.$('select[aria-label="Repeat this reminder"]')).not.toBeNull();
    await ui.click(ui.$('.rem-picker [data-fold="when"]'));
    expect(ui.$('.rem-picker [data-day]')).toBeNull(); // folds again
  });
});
