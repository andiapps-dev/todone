// Using ToDone's own calendar and time buttons the way a person does.
import type { boot } from './harness';

type UI = Awaited<ReturnType<typeof boot>>;

/** Open the reminder popup from the task's details, unless it is already up. */
export async function openRemind(ui: UI): Promise<void> {
  if (!ui.$('.rem-popup')) await ui.click(ui.$('.add-reminder'));
}

/** One line of the popup's list, e.g. "Tomorrow morning" or "Pick date & time" (null if it is not offered). */
export const whenItem = (ui: UI, text: string): HTMLButtonElement | null => ui.find('.rem-popup .when-item', text) as HTMLButtonElement | null;

/** Open the popup and tap one line of it. */
export async function remind(ui: UI, text: string): Promise<void> {
  await openRemind(ui);
  await ui.click(whenItem(ui, text));
}

/** The popup's repeat options are folded until asked for. */
export async function openRepeat(ui: UI): Promise<void> {
  const row = ui.$('.rem-picker [data-fold="repeat"]');
  if (row && row.getAttribute('aria-expanded') === 'false') await ui.click(row);
}

/** Close the popup with its own ✕. */
export async function closePopup(ui: UI): Promise<void> {
  await ui.click(ui.$('.sheet.popup .sheet-close'));
}

/** Turn the calendar inside `within` to the month of `day` and tap it. */
export async function pickDay(ui: UI, day: string, within = '.rem-picker'): Promise<void> {
  const there = () => ui.$(`${within} [data-day="${day}"]`);
  for (let i = 0; i < 200 && !there(); i++) {
    const first = ui.$(`${within} [data-day]`)!.getAttribute('data-day')!;
    ui.$<HTMLButtonElement>(`${within} [aria-label="${day < first ? 'Previous' : 'Next'} month"]`)!.click();
    ui.flush();
  }
  await ui.click(there());
}

/** A task's due date from its own "Pick date…" button, in its details or its menu. */
export async function pickDue(ui: UI, day: string, within = '.date-chips'): Promise<void> {
  if (!ui.$('.sheet.popup .cal')) await ui.click(ui.$(`${within} .pick-date`));
  await pickDay(ui, day, '.sheet.popup');
}

/** `clock` is 24-hour ("19:05"); the test browser writes times on a 12-hour clock. */
export async function pickTime(ui: UI, clock: string, within = '.rem-picker'): Promise<void> {
  const [h, m] = clock.split(':').map(Number);
  const other = ui.$(`${within} .other-time`); // the common times are chips; any other is behind "Other…"
  if (other && other.getAttribute('aria-expanded') === 'false') await ui.click(other);
  await ui.click(ui.find(`${within} .ampm .pick`, h >= 12 ? 'PM' : 'AM'));
  await ui.click(ui.$(`${within} [data-hour="${h % 12 || 12}"]`));
  await ui.type(ui.$(`${within} [aria-label="Exact minute"]`), String(m));
}

/** A time in Settings: open it, pick, and save. */
export async function setTime(ui: UI, label: string, clock: string): Promise<void> {
  await ui.click(ui.$(`button[aria-label^="${label}"]`));
  await pickTime(ui, clock, '.time-field-pick');
  await ui.click(ui.find('.time-field-pick button', 'Save time'));
}

export async function setReminderAt(ui: UI, day: string, clock: string): Promise<void> {
  await pickDay(ui, day);
  await pickTime(ui, clock);
  await ui.click(ui.$('.rem-picker .rem-set'));
}
