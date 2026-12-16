// Using ToDone's own calendar and time buttons the way a person does.
import type { boot } from './harness';

type UI = Awaited<ReturnType<typeof boot>>;

/** The reminder picker keeps its calendar and its repeat options folded; open one the way a person does. */
export async function unfold(ui: UI, which: 'when' | 'repeat', within = '.rem-picker'): Promise<void> {
  const row = ui.$(within + ' [data-fold="' + which + '"]');
  if (row && row.getAttribute('aria-expanded') === 'false') await ui.click(row);
}

/** Turn the calendar inside `within` to the month of `day` and tap it. */
export async function pickDay(ui: UI, day: string, within = '.rem-picker'): Promise<void> {
  if (within === '.rem-picker') await unfold(ui, 'when');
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
  if (!ui.$(`${within} .cal`)) await ui.click(ui.$(`${within} .pick-date`));
  await pickDay(ui, day, within);
}

/** `clock` is 24-hour ("19:05"); the test browser writes times on a 12-hour clock. */
export async function pickTime(ui: UI, clock: string, within = '.rem-picker'): Promise<void> {
  const [h, m] = clock.split(':').map(Number);
  if (within === '.rem-picker') await unfold(ui, 'when');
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
