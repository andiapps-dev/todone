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
