// @vitest-environment jsdom
// Asked for: Move should start where you are, not at a list of lists with the places shown from the top; getting to the
// top should still be easy; and one screen for it, whether moving one task or several. Reported with it: on a computer
// the box was too narrow.
import { readdirSync, readFileSync } from 'node:fs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { boot } from './harness';

vi.setConfig({ testTimeout: 20_000 });

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

async function party() {
  ui = await boot();
  const e = ui.app.engine!;
  const list = e.createList('Party');
  e.createList('Other list');
  const venue = e.addTask(list, 'Venue', { index: -1 })!;
  const food = e.addTask(list, 'Food', { index: -1 })!;
  const drinks = e.addTask(list, 'Drinks', { parent: food, index: -1 })!;
  const cake = e.addTask(list, 'Cake', { parent: drinks, index: -1 })!;
  const music = e.addTask(list, 'Music', { index: -1 })!;
  await ui.go(`#/l/${list}`);
  return { e, list, venue, food, drinks, cake, music };
}
async function move(id: string) {
  ui.app.openActions(id, 'move');
  await ui.settle();
  await ui.settle();
}
const rows = () => ui.$$('.place-list .place-row').map((r) => r.textContent!.replace('↳', '').replace(/\s+/g, ' ').trim());
const top = () => ui.$<HTMLButtonElement>('.place-first')!;

describe('Move opens where the task is', () => {
  it('on its list, with the places in order and the task and its parent marked', async () => {
    const t = await party();
    await move(t.cake);
    expect(ui.$('[aria-label="Move to"]')).toBeNull(); // no list of lists first
    expect(ui.$('.place-top')!.textContent).toContain('Party');
    expect(rows()).toEqual(['Venue', 'Food', 'Drinksit is in here now', 'Cakethis task', 'Music']);
    expect(ui.$$('[data-here]').length).toBeGreaterThan(0); // what it scrolls to
  });

  it('marks a task that is at the top level in its place among the others', async () => {
    const t = await party();
    await move(t.music);
    expect(rows()).toEqual(['Venue', 'Food', 'Drinks', 'Cake', 'Musicthis task']);
  });

  it('keeps the top of the list outside the scrolling part, one tap away', async () => {
    const t = await party();
    await move(t.cake);
    expect(top().textContent).toContain('Top of this list');
    expect(top().closest('.place-list')).toBeNull();
    await ui.click(top());
    expect(t.e.tasks(t.list, null)[0].title).toBe('Cake');
    expect(ui.$('.toast')!.textContent).toContain('Moved to the top level');
  });

  it('moves a task already at the top level up to first, with Undo', async () => {
    const t = await party();
    await move(t.music);
    await ui.click(top());
    expect(t.e.tasks(t.list, null).map((x) => x.title)).toEqual(['Music', 'Venue', 'Food']);
    expect(t.e.task(t.music)!.deleted).toBe(false); // only its place changed
    expect(ui.$('.toast')!.textContent).toContain('Moved to the top');
    await ui.click(ui.$('.toast button'));
    expect(t.e.tasks(t.list, null).map((x) => x.title)).toEqual(['Venue', 'Food', 'Music']);
  });

  it('cannot choose the top for what is already first, or in a sorted list', async () => {
    const t = await party();
    await move(t.venue);
    expect(top().disabled).toBe(true);
    await ui.click(ui.$('.sheet-close'));
    t.e.setSortMode(t.list, 'alpha');
    await move(t.music);
    expect(top().disabled).toBe(true);
  });

  it('has the other lists behind “Change list”', async () => {
    const t = await party();
    await move(t.cake);
    await ui.click(ui.find('button', 'Change list'));
    expect(ui.$$('[aria-label="Move to"] button').map((b) => b.textContent!.trim())).toEqual(expect.arrayContaining(['Other list', 'Party (this list)']));
  });
});

describe('moving several', () => {
  it('uses the same screen, opening on their list', async () => {
    const t = await party();
    ui.app.startSelect(t.venue);
    ui.app.toggleSelect(t.music);
    await ui.settle();
    await ui.click(ui.$('button[aria-label="Move the selected tasks"]'));
    expect(ui.$('.place-top')!.textContent).toContain('Party');
    expect(rows()).toEqual(['Venuemoving', 'Food', 'Drinks', 'Cake', 'Musicmoving']);
    await ui.click(ui.find('.place-list button', 'Food'));
    expect(t.e.tasks(t.list, t.food).map((x) => x.title)).toEqual(['Venue', 'Music', 'Drinks']);
  });

  it('asks which list first when they come from different ones', async () => {
    const t = await party();
    const other = t.e.listIds().find((id) => t.e.listName(id) === 'Other list')!;
    const far = t.e.addTask(other, 'Far')!;
    ui.app.startSelect(t.venue);
    ui.app.toggleSelect(far);
    await ui.settle();
    await ui.click(ui.$('button[aria-label="Move the selected tasks"]'));
    expect(ui.$('.place-list')).toBeNull();
    expect(ui.$('[aria-label="Move to"]')).not.toBeNull();
  });
});

describe('one move screen, with room in it', () => {
  const src = (p: string) => readFileSync(`src/${p}`, 'utf8');

  it('is the only place the places are listed', () => {
    const listing = readdirSync('src/components').filter((f) => /place-list/.test(src(`components/${f}`)));
    expect(listing).toEqual(['MovePicker.svelte']);
    for (const f of ['TaskActions.svelte', 'SelectBar.svelte']) {
      expect(src(`components/${f}`)).toContain('<MovePicker');
      expect(src(`components/${f}`)).not.toMatch(/moveTask\(|moveToListTargets/);
    }
  });

  it('widens the pop-up on a computer for it', async () => {
    const t = await party();
    ui.app.openActions(t.cake);
    await ui.settle();
    expect(ui.$('.sheet')!.classList.contains('roomy')).toBe(false); // the menu is as narrow as before
    await ui.click(ui.find('.action-list button', 'Move…'));
    expect(ui.$('.sheet')!.classList.contains('roomy')).toBe(true);
    expect(src('app.css')).toMatch(/\.sheet\.popover\.roomy \{ width: min\(480px/);
  });
});
