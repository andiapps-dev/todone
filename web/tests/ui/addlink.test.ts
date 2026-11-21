// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { normalizeLink } from '../../src/lib/share';
import { boot } from './harness';

let ui: Awaited<ReturnType<typeof boot>>;
afterEach(() => {
  ui?.close();
  vi.unstubAllGlobals();
});

describe('a link typed by hand', () => {
  it('gets https:// when it has none, and loses tracking', () => {
    expect(normalizeLink('www.reddit.com/r/selfhosted/comments/abc/')).toBe('https://www.reddit.com/r/selfhosted/comments/abc/');
    expect(normalizeLink('  https://example.com/a?utm_source=x&id=7  ')).toBe('https://example.com/a?id=7');
    expect(normalizeLink('http://example.com')).toBe('http://example.com/');
  });
  it('refuses what is not a web address', () => {
    for (const bad of ['', 'milk', 'two words.com', 'javascript:alert(1)', 'ftp://example.com/x', 'mailto:a@b.com', 'https://nodot']) {
      expect(normalizeLink(bad), bad).toBeNull();
    }
  });
});

describe('adding a link to a task that has none', () => {
  async function aTask() {
    ui = await boot();
    await ui.add('New list name', 'Tech projects');
    await ui.add('New task', 'www.reddit.com');
    await ui.click(ui.$('li.task .task-main'));
    const e = ui.app.engine!;
    return { e, id: e.tasks(e.listIds()[0], null)[0].id };
  }

  it('saves it and shows it as the task\'s link', async () => {
    const { e, id } = await aTask();
    await ui.type(ui.$('input[aria-label="Add a link"]'), 'https://www.reddit.com/r/selfhosted/comments/abc/post/');
    await ui.click(ui.$('form.link-add button[type="submit"]'));
    expect(e.task(id)!.url).toBe('https://www.reddit.com/r/selfhosted/comments/abc/post/');
    expect(ui.$('a.link-open')).not.toBeNull();
    expect(ui.$('form.link-add')).toBeNull(); // there is a link now, so no box
  });

  it('explains when it is not a link, and saves nothing', async () => {
    const { e, id } = await aTask();
    await ui.type(ui.$('input[aria-label="Add a link"]'), 'not a link');
    await ui.click(ui.$('form.link-add button[type="submit"]'));
    expect(ui.$('.link-error')!.textContent).toContain('web address');
    expect(e.task(id)!.url).toBeNull();
  });

  it('is not offered to someone who can only view the list', async () => {
    ui = await boot();
    const stamp = '0000000000001-0000-srv';
    const list = '11111111-1111-4111-8111-1111111111aa';
    const task = '22222222-2222-4222-8222-2222222222aa';
    const me = ui.app.user!;
    ui.server.on('/api/sync/pull', () => ({
      json: {
        lists: [{ id: list, owner: { userId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', username: 'olga', displayName: 'Olga', role: 'owner' }, role: 'viewer', version: 1, members: [{ userId: me.id, username: me.username, displayName: me.displayName, role: 'viewer' }] }],
        entities: [
          { type: 'list', id: list, listId: list, fields: { name: { value: 'Shared', stamp } }, rev: 1 },
          { type: 'task', id: task, listId: list, fields: { list_id: { value: list, stamp }, parent_id: { value: null, stamp }, title: { value: 'Look only', stamp }, position: { value: 'V', stamp } }, rev: 2 },
        ],
        removed: [],
      },
    }));
    await ui.app.engine!.sync();
    await ui.settle();
    await ui.go(`#/l/${list}/t/${task}`);
    expect(ui.$('.sheet')).not.toBeNull();
    expect(ui.$('input[aria-label="Add a link"]')).toBeNull();
  });
});
