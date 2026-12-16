// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

async function inList() {
  ui = await boot();
  await ui.add('New list name', 'Home');
  return ui.app.engine!;
}
const typeIn = (text: string) => ui.type(ui.$('form.composer input'), text);

describe('typing a date, time or repeat into a new task', () => {
  it('shows what was understood before anything is added', async () => {
    await inList();
    await typeIn('Water plants every tuesday at 9am');
    const p = ui.$('.quick-preview')!;
    expect(p.querySelector('.quick-title')!.textContent).toBe('Water plants');
    expect(p.textContent).toContain('↻ Every Tue');
    expect(p.textContent).toContain('⏰');
  });

  it('adds the task with its date and repeat, without the words in the title', async () => {
    const e = await inList();
    await typeIn('Take out the bins every tuesday');
    await ui.click(ui.$('.composer-send'));
    const t = e.tasks(e.listIds()[0], null)[0];
    expect(t.title).toBe('Take out the bins');
    expect(t.repeat).toBe('weekly');
    expect(t.repeatDays).toEqual([2]);
    expect(t.due).not.toBeNull();
    expect(ui.$('.quick-preview')).toBeNull();
  });

  it('sets a one-off reminder when a time is given', async () => {
    const e = await inList();
    await typeIn('Call mom tomorrow at 9am');
    await ui.click(ui.$('.composer-send'));
    const t = e.tasks(e.listIds()[0], null)[0];
    expect(t.title).toBe('Call mom');
    expect(e.reminderAt(t.id)).not.toBeNull();
  });

  it('keeps the words as typed when the person says so', async () => {
    const e = await inList();
    await typeIn('Read Monday morning blues');
    expect(ui.$('.quick-preview')).not.toBeNull();
    await ui.click(ui.$('.quick-preview button'));
    expect(ui.$('.quick-preview')).toBeNull();
    await ui.click(ui.$('.composer-send'));
    const t = e.tasks(e.listIds()[0], null)[0];
    expect(t.title).toBe('Read Monday morning blues');
    expect(t.due).toBeNull();
  });

  it('says so when it had to guess', async () => {
    await inList();
    await typeIn('Call mom tomorrow at 6');
    expect(ui.$('.quick-doubt')!.textContent).toContain('No AM or PM');
  });

  it('leaves ordinary tasks alone, and never turns a whole title into a date', async () => {
    const e = await inList();
    await typeIn('Buy milk');
    expect(ui.$('.quick-preview')).toBeNull();
    await ui.click(ui.$('.composer-send'));
    await typeIn('tomorrow');
    expect(ui.$('.quick-preview')).toBeNull();
    await ui.click(ui.$('.composer-send'));
    expect(e.tasks(e.listIds()[0], null).map((t) => t.title)).toEqual(['tomorrow', 'Buy milk']); // the newer one is on top
  });

  it('is not used for naming a list', async () => {
    ui = await boot();
    await ui.type(ui.$('form.composer input'), 'Plans for tomorrow');
    expect(ui.$('.quick-preview')).toBeNull();
  });
});

describe('the other ways of writing a date', () => {
  const p2 = (n: number) => String(n).padStart(2, '0');
  const ymd = (d: Date) => `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}`;
  async function added(text: string) {
    const e = await inList();
    await typeIn(text);
    await ui.click(ui.$('.composer-send'));
    const t = e.tasks(e.listIds()[0], null)[0];
    return { e, t, reminder: e.reminderAt(t.id) };
  }

  it('next month is the 1st, and next week the coming Monday, with a note saying so', async () => {
    const now = new Date();
    await inList();
    await typeIn('Pay rent next month');
    expect(ui.$('.quick-preview .quick-title')!.textContent).toBe('Pay rent');
    expect(ui.$('.quick-doubt')!.textContent).toContain('I took “next month” to mean');
    await ui.click(ui.$('.composer-send'));
    const e = ui.app.engine!;
    const t = e.tasks(e.listIds()[0], null)[0];
    expect(t.title).toBe('Pay rent');
    expect(t.due).toBe(ymd(new Date(now.getFullYear(), now.getMonth() + 1, 1)));
    await typeIn('Call the school next week');
    await ui.click(ui.$('.composer-send'));
    const w = e.tasks(e.listIds()[0], null)[0];
    expect(w.title).toBe('Call the school');
    expect(new Date(`${w.due}T12:00:00`).getDay()).toBe(1);
  });

  it('a part of the day sets a reminder at its usual time, and says it chose it', async () => {
    await inList();
    await typeIn('Gym tomorrow morning');
    expect(ui.$('.quick-doubt')!.textContent).toContain('No time was given for “morning”; I used 9:00 AM.');
    await ui.click(ui.$('.composer-send'));
    const e = ui.app.engine!;
    const t = e.tasks(e.listIds()[0], null)[0];
    expect(t.title).toBe('Gym');
    const r = new Date(e.reminderAt(t.id)!);
    expect([r.getHours(), r.getMinutes()]).toEqual([9, 0]);
  });

  it('a time that is said settles AM or PM from the part of the day, so there is nothing to guess', async () => {
    await inList();
    await typeIn('Call mom tomorrow evening at 7');
    expect(ui.$('.quick-doubt')).toBeNull();
    await ui.click(ui.$('.composer-send'));
    const e = ui.app.engine!;
    const r = new Date(e.reminderAt(e.tasks(e.listIds()[0], null)[0].id)!);
    expect([r.getHours(), r.getMinutes()]).toEqual([19, 0]);
  });

  it('every other Tuesday repeats every two weeks', async () => {
    const { t } = await added('Take out the trash every other tuesday');
    expect(t.title).toBe('Take out the trash');
    expect([t.repeat, t.repeatEvery, t.repeatDays]).toEqual(['weekly', 2, [2]]);
  });

  it('several weekdays in a row repeat weekly, and the preview says how it was read', async () => {
    await inList();
    await typeIn('Gym monday, wednesday and friday');
    expect(ui.$('.quick-doubt')!.textContent).toContain('every week on those days');
    await ui.click(ui.$('.composer-send'));
    const e = ui.app.engine!;
    const t = e.tasks(e.listIds()[0], null)[0];
    expect([t.title, t.repeat, t.repeatDays]).toEqual(['Gym', 'weekly', [1, 3, 5]]);
  });

  it('the day of the month, with or without a year, and a day before a month name', async () => {
    expect((await added('Dentist on dec 3 2027')).t.due).toBe('2027-12-03');
    ui.close();
    expect((await added('Dentist on 3 dec 2027')).t.due).toBe('2027-12-03');
    ui.close();
    expect((await added('Dentist 12/3/2027')).t.due).toBe('2027-12-03');
    ui.close();
    const t = (await added('Pay the bill on the 1st')).t;
    expect(t.title).toBe('Pay the bill');
    expect(new Date(`${t.due}T12:00:00`).getDate()).toBe(1);
  });

  it('remind me sets a reminder, and is not part of the title', async () => {
    const { t, reminder } = await added('Remind me to call mom tomorrow');
    expect(t.title).toBe('Call mom');
    const r = new Date(reminder!);
    expect([r.getHours(), r.getMinutes()]).toEqual([9, 0]);
  });

  it('leaves alone what only looks like a date', async () => {
    await inList();
    for (const text of ['Buy 2 may flowers', 'Read chapter 5 may', 'Book club first monday of the month', 'Morning routine', 'Remind me to call mom', 'Take 1/2 a pill']) {
      await typeIn(text);
      expect(ui.$('.quick-preview'), text).toBeNull();
    }
  });
});
