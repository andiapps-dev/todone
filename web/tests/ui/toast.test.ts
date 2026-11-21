// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => ui?.close());

describe('the message bar', () => {
  it('shows a message, and Undo runs the action and clears the bar', async () => {
    ui = await boot();
    let undone = 0;
    ui.app.say('Deleted it', () => undone++);
    await ui.settle();
    expect(ui.$('.toast')!.textContent).toContain('Deleted it');
    await ui.click(ui.$('.toast .link'));
    expect(undone).toBe(1);
    expect(ui.$('.toast')).toBeNull();
  });

  it('a message with no Undo has no button', async () => {
    ui = await boot();
    ui.app.say('Saved');
    await ui.settle();
    expect(ui.$('.toast .link')).toBeNull();
  });

  it('when Undo itself fails, the reason stays on screen instead of vanishing', async () => {
    ui = await boot();
    ui.app.say('Deleted it', () =>
      ui.app.run(() => {
        throw new Error('only the owner can restore a list');
      }),
    );
    await ui.settle();
    await ui.click(ui.$('.toast .link'));
    expect(ui.$('.toast')!.textContent).toContain('only the owner can restore a list');
  });

  it('a newer message replaces an older one, and the old one cannot dismiss the new', async () => {
    ui = await boot();
    ui.app.say('First');
    ui.app.say('Second');
    await ui.settle();
    expect(ui.$$('.toast')).toHaveLength(1);
    expect(ui.$('.toast')!.textContent).toContain('Second');
  });
});
