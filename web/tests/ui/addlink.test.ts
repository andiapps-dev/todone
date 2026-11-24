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
    for (const bad of ['', 'milk', 'two words.com', 'javascript:alert(1)', 'javascript://x%0Aalert(1)', 'mailto:a@b.com', 'https://nodot', 'file:///etc/passwd', 'data:text/html,x', 'nn://', 'ms-msdt://x']) {
      expect(normalizeLink(bad), bad).toBeNull();
    }
  });
  it('keeps a link into another app exactly as typed', () => {
    expect(normalizeLink('nn://note/69d90b5a50197fd9aac516dd')).toBe('nn://note/69d90b5a50197fd9aac516dd');
    expect(normalizeLink('  obsidian://open?vault=Notes&file=Today  ')).toBe('obsidian://open?vault=Notes&file=Today');
    expect(normalizeLink('slack://channel?team=T1&id=C1')).toBe('slack://channel?team=T1&id=C1');
  });
  it('still reads host:port as a web address, not as an app', () => {
    expect(normalizeLink('example.com:8080/x')).toBe('https://example.com:8080/x');
  });
});

describe('adding a link to a task that has none', () => {
  async function aTask() {
    ui = await boot();
    await ui.add('New list name', 'Tech projects');
    await ui.add('New task', 'www.reddit.com');
    await ui.openDetails(ui.$('li.task'));
    const e = ui.app.engine!;
    return { e, id: e.tasks(e.listIds()[0], null)[0].id };
  }

  it('saves it and shows it as the task\'s link', async () => {
    const { e, id } = await aTask();
    await ui.type(ui.$('input[aria-label="Add a link"]'), 'https://www.reddit.com/r/selfhosted/comments/abc/post/');
    ui.$<HTMLFormElement>('form.link-add')!.requestSubmit(); // Enter, or Go on a phone's keyboard
    await ui.settle();
    expect(e.task(id)!.url).toBe('https://www.reddit.com/r/selfhosted/comments/abc/post/');
    expect(ui.$('a.link-open')).not.toBeNull();
    expect(ui.$('form.link-add')).toBeNull(); // there is a link now, so no box
  });

  it('explains when it is not a link, and saves nothing', async () => {
    const { e, id } = await aTask();
    await ui.type(ui.$('input[aria-label="Add a link"]'), 'not a link');
    ui.$<HTMLFormElement>('form.link-add')!.requestSubmit();
    await ui.settle();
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

describe('how a link gets saved: no Add button', () => {
  async function aTask() {
    ui = await boot();
    await ui.add('New list name', 'Tech projects');
    await ui.add('New task', 'Meeting notes');
    await ui.openDetails(ui.$('li.task'));
    const e = ui.app.engine!;
    return { e, id: e.tasks(e.listIds()[0], null)[0].id };
  }
  const input = () => ui.$<HTMLInputElement>('input[aria-label="Add a link"]')!;
  const paste = async (text: string) => {
    const ev = new Event('paste', { bubbles: true, cancelable: true }) as Event & { clipboardData: unknown };
    ev.clipboardData = { getData: () => text };
    input().dispatchEvent(ev);
    await ui.settle();
    return ev;
  };

  it('has no button to press', async () => {
    await aTask();
    await ui.type(input(), 'https://example.com/a');
    expect(ui.$('form.link-add button')).toBeNull();
  });

  it('pasting a link saves it on the spot', async () => {
    const { e, id } = await aTask();
    const ev = await paste('https://www.example.com/a?utm_source=x&id=7');
    expect(ev.defaultPrevented).toBe(true);
    expect(e.task(id)!.url).toBe('https://www.example.com/a?id=7');
    expect(ui.$('form.link-add')).toBeNull();
  });

  it('pasting anything else is an ordinary paste: nothing is saved, nothing is complained about', async () => {
    const { e, id } = await aTask();
    const ev = await paste('some words');
    expect(ev.defaultPrevented).toBe(false);
    expect(e.task(id)!.url).toBeNull();
    expect(ui.$('.link-error')).toBeNull();
  });

  it('leaving the box with a link in it saves it; with something that is not one, says so', async () => {
    const { e, id } = await aTask();
    await ui.type(input(), 'nn://note/69d90b5a50197fd9aac516dd');
    input().dispatchEvent(new FocusEvent('blur'));
    await ui.settle();
    expect(e.task(id)!.url).toBe('nn://note/69d90b5a50197fd9aac516dd');
  });

  it('leaving it with words in it explains, and leaving it empty says nothing', async () => {
    const { e, id } = await aTask();
    input().dispatchEvent(new FocusEvent('blur'));
    await ui.settle();
    expect(ui.$('.link-error')).toBeNull();
    await ui.type(input(), 'remember this');
    input().dispatchEvent(new FocusEvent('blur'));
    await ui.settle();
    expect(ui.$('.link-error')!.textContent).toContain('app link');
    expect(e.task(id)!.url).toBeNull();
  });
});

describe('a link into another app', () => {
  async function withLink(url: string) {
    ui = await boot();
    await ui.add('New list name', 'Notes');
    await ui.add('New task', 'Meeting notes');
    const e = ui.app.engine!;
    const id = e.tasks(e.listIds()[0], null)[0].id;
    e.setUrl(id, url);
    await ui.settle();
    return { e, id };
  }

  it('is named for the app, and is opened in place, not in a new tab that would be left empty', async () => {
    await withLink('nn://note/69d90b5a50197fd9aac516dd');
    expect(ui.$('li.task .chips')!.textContent).toContain('Notesnook');
    const row = ui.$<HTMLAnchorElement>('li.task a.open-link')!;
    expect(row.getAttribute('href')).toBe('nn://note/69d90b5a50197fd9aac516dd');
    expect(row.hasAttribute('target')).toBe(false);
    await ui.openDetails(ui.$('li.task'));
    const open = ui.$<HTMLAnchorElement>('.sheet a.link-open')!;
    expect(open.getAttribute('href')).toBe('nn://note/69d90b5a50197fd9aac516dd');
    expect(open.hasAttribute('target')).toBe(false);
    expect(open.querySelector('.link-host')!.textContent).toBe('Notesnook');
  });

  it('another app without a known name shows its scheme', async () => {
    await withLink('obsidian://open?vault=Notes');
    expect(ui.$('li.task .chips')!.textContent).toContain('obsidian://');
  });

  it('a web link still shows its site and opens in a new tab', async () => {
    await withLink('https://www.example.com/a');
    expect(ui.$('li.task .chips')!.textContent).toContain('example.com');
    expect(ui.$<HTMLAnchorElement>('li.task a.open-link')!.getAttribute('target')).toBe('_blank');
  });
});
