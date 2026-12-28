import { describe, expect, it } from 'vitest';
import { describeLink as appDescribeLink } from '../src/lib/share';
// The extension is plain JavaScript (no build step), so it is imported as is.
import { buildPayload, describeLink, isGenericTitle, isOlder, isSavable, normalizeServer, outlookDeepLink, outlookMessage, pageToDraft, pickCategory, planSave, tidy } from '../public/extension/lib.js';

describe('the extension: connecting', () => {
  it('turns whatever was typed into a server address', () => {
    expect(normalizeServer('todone.example.org')).toBe('https://todone.example.org');
    expect(normalizeServer('  https://todone.example.org/  ')).toBe('https://todone.example.org');
    expect(normalizeServer('http://192.168.1.5:8110/x/y')).toBe('http://192.168.1.5:8110');
    expect(normalizeServer('')).toBe('');
    expect(normalizeServer('javascript:alert(1)')).toBe('');
    expect(normalizeServer('ftp://example.com')).toBe('');
  });

  it('knows when a newer version is available', () => {
    expect(isOlder('1.0.0', '1.0.1')).toBe(true);
    expect(isOlder('1.9.0', '1.10.0')).toBe(true); // numbers, not text
    expect(isOlder('1.0.0', '1.0.0')).toBe(false);
    expect(isOlder('2.0.0', '1.9.9')).toBe(false);
    expect(isOlder('1.0', '1.0.1')).toBe(true);
  });
});

describe('the extension: what gets saved', () => {
  it('only offers to save ordinary web pages', () => {
    expect(isSavable('https://www.reddit.com/r/x/comments/1')).toBe(true);
    expect(isSavable('http://192.168.1.5/page')).toBe(true);
    for (const u of ['chrome://extensions', 'chrome-extension://abc/popup.html', 'about:blank', 'file:///home/x.html', 'https://chromewebstore.google.com/detail/x', 'not a url', '']) {
      expect(isSavable(u), u).toBe(false);
    }
  });

  it('prefers what you selected over the page description, and tidies it', () => {
    const tab = { title: 'Tab title', url: 'https://example.com/a' };
    const page = { title: 'Page title', url: 'https://example.com/canon', description: 'A long\n\n  description', selection: '' };
    expect(pageToDraft(page, tab)).toEqual({ title: 'Page title', url: 'https://example.com/canon', summary: 'A long description' });
    expect(pageToDraft({ ...page, selection: 'the bit I cared about' }, tab).summary).toBe('the bit I cared about');
  });

  it('falls back to the tab when the page could not be read', () => {
    expect(pageToDraft(null, { title: 'A PDF', url: 'https://example.com/x.pdf' })).toEqual({ title: 'A PDF', url: 'https://example.com/x.pdf', summary: '' });
  });

  it('caps long text without cutting words in half badly', () => {
    expect(tidy('x'.repeat(2000), 100).length).toBeLessThanOrEqual(100);
    expect(tidy('  hello   world ', 50)).toBe('hello world');
  });

  it('asks for exactly one of an existing list or a new one', () => {
    const draft = { title: 'T', url: 'https://example.com/', summary: 'S' };
    expect(buildPayload(draft, { listId: 'abc' })).toEqual({ url: 'https://example.com/', title: 'T', summary: 'S', listId: 'abc' });
    expect(buildPayload(draft, { newList: '  Watch later ' })).toEqual({ url: 'https://example.com/', title: 'T', summary: 'S', newList: 'Watch later' });
    expect('listId' in buildPayload(draft, { newList: 'X', listId: 'abc' })).toBe(false);
  });
});

describe('the extension: save straight to the default list, or ask', () => {
  const lists = [{ id: 'a', name: 'Reading' }, { id: 'b', name: 'Watch later' }];

  it('saves straight to the default list when one is chosen and the person does not want to be asked', () => {
    expect(planSave({ lists, defaultList: 'b', ask: false }, 'a')).toEqual({ mode: 'quick', listId: 'b', selected: 'b' });
  });

  it('asks when told to ask each time, with the default already picked', () => {
    expect(planSave({ lists, defaultList: 'b', ask: true }, 'a')).toEqual({ mode: 'form', listId: '', selected: 'b' });
  });

  it('asks when no default is chosen, starting from the list used last time', () => {
    expect(planSave({ lists, defaultList: '', ask: false }, 'a')).toEqual({ mode: 'form', listId: '', selected: 'a' });
    expect(planSave({ lists, defaultList: '', ask: false }, 'gone')).toEqual({ mode: 'form', listId: '', selected: '' });
    expect(planSave({ lists, defaultList: '', ask: false }, undefined)).toEqual({ mode: 'form', listId: '', selected: '' });
  });

  it('never saves to a list that is not among the places it can save to', () => {
    // The server already leaves out a default the person has lost; this is the extension's own check.
    expect(planSave({ lists, defaultList: 'zzz', ask: false }, 'a')).toEqual({ mode: 'form', listId: '', selected: 'a' });
  });

  it('copes with an older server that says nothing about a default', () => {
    expect(planSave({ lists }, 'b')).toEqual({ mode: 'form', listId: '', selected: 'b' });
    expect(planSave({}, 'b')).toEqual({ mode: 'form', listId: '', selected: '' });
    expect(planSave(undefined, undefined)).toEqual({ mode: 'form', listId: '', selected: '' });
    expect(planSave({ lists: 'nope' }, 'b').mode).toBe('form');
  });
});

describe('the extension: which category a save starts in', () => {
  const inbox = { id: 'i', name: 'Inbox', categories: [{ id: 'r', name: 'To review' }, { id: 'l', name: 'Look at later' }] };

  it('starts in Look at later (any case) when the list has one and nothing was chosen before', () => {
    expect(pickCategory(inbox, {})).toBe('l');
    expect(pickCategory({ id: 'x', categories: [{ id: 'q', name: ' LOOK AT LATER ' }] }, undefined)).toBe('q');
  });

  it('starts in no category when the list has no Look at later', () => {
    expect(pickCategory({ id: 'x', categories: [{ id: 'q', name: 'Produce' }] }, {})).toBe('');
    expect(pickCategory({ id: 'x' }, {})).toBe('');
    expect(pickCategory(undefined, {})).toBe('');
  });

  it('remembers what was chosen last in that list, including no category, and forgets a deleted one', () => {
    expect(pickCategory(inbox, { i: 'r' })).toBe('r');
    expect(pickCategory(inbox, { i: '' })).toBe('');
    expect(pickCategory(inbox, { i: 'deleted' })).toBe('l');
    expect(pickCategory(inbox, { other: 'r' })).toBe('l');
  });

  it('sends a category only with an existing list', () => {
    const draft = { title: 'T', url: 'https://example.com/', summary: 'S' };
    expect(buildPayload(draft, { listId: 'i', categoryId: 'l' })).toEqual({ ...draft, listId: 'i', categoryId: 'l' });
    expect('categoryId' in buildPayload(draft, { listId: 'i', categoryId: '' })).toBe(false);
    expect('categoryId' in buildPayload(draft, { newList: 'New', categoryId: 'l' })).toBe(false);
  });
});

describe('the extension: an email open in Outlook on the web', () => {
  // The shape of what Outlook gives (all values made up): the page title is only the folder.
  const headings = ['Navigation pane', 'Inbox', 'Build failed: Nightly report', 'Build Bot<notifications@example.com>', 'To:example/website', 'Cc:Build activity', 'Tue 3/3/2026 9:15 AM', 'Nightly report workflow run'];
  const here = 'https://outlook.live.com/mail/inbox/id/AAkALgSAMPLEonlyNotARealMessage%2FAb0Cd1Ef2%2Bgh3NgAA?deeplink=mail%2F';

  it('saves the link that opens that message from a new tab, with the id untouched', () => {
    expect(outlookDeepLink(here)).toBe('https://outlook.live.com/owa/?ItemID=AAkALgSAMPLEonlyNotARealMessage%2FAb0Cd1Ef2%2Bgh3NgAA&exvsurl=1&viewmodel=ReadMessageItem');
    expect(outlookDeepLink('https://outlook.office.com/mail/0/sentitems/id/AAA%3D')).toBe('https://outlook.office.com/owa/?ItemID=AAA%3D&exvsurl=1&viewmodel=ReadMessageItem');
  });

  it('leaves every other address alone, including Outlook pages that are not one message', () => {
    for (const u of ['https://outlook.live.com/mail/0/inbox', 'https://outlook.live.com/calendar/', 'https://example.com/mail/inbox/id/AAA', 'https://outlook.live.com.evil.example/mail/inbox/id/AAA', 'not a url', '']) {
      expect(outlookDeepLink(u), u).toBe(u);
    }
  });

  it('takes the subject from the heading after the folder, with the sender and time as the notes', () => {
    expect(outlookMessage(headings, 'Inbox - Sam Example - Outlook')).toEqual({ folder: 'Inbox', subject: 'Build failed: Nightly report', from: 'Build Bot<notifications@example.com>', when: 'Tue 3/3/2026 9:15 AM' });
    const draft = pageToDraft({ title: 'Inbox - Sam Example - Outlook', url: here, description: '', selection: '', headings }, null);
    expect(draft.title).toBe('Inbox: Build failed: Nightly report');
    expect(draft.url).toContain('/owa/?ItemID=');
    expect(draft.summary).toBe('From Build Bot<notifications@example.com> · Tue 3/3/2026 9:15 AM');
  });

  it('is not fooled by the icon characters Outlook puts inside its folder headings', () => {
    const real = ['Navigation pane', 'Inbox', 'Inbox\uF15C', '\u200BRelease 1.29.0', 'fosrl<n@github.com>', 'Mon 12/28/2026 12:37 PM'];
    expect(pageToDraft({ title: 'Inbox - Sam - Outlook', url: here, headings: real }, null).title).toBe('Inbox: Release 1.29.0');
  });

  it('still finds the subject when the page title is the generic "Mail", and prefers a selection for the notes', () => {
    expect(outlookMessage(headings, 'Mail - Sam Example - Outlook')?.subject).toBe('Build failed: Nightly report');
    expect(pageToDraft({ title: 'Mail', url: here, selection: 'the part I need', headings }, null).summary).toBe('the part I need');
  });

  it('uses the page as it is when no message looks to be open', () => {
    expect(outlookMessage(['Navigation pane', 'Inbox'], 'Inbox - Sam Example - Outlook')).toBeNull();
    expect(outlookMessage([], 'x')).toBeNull();
    expect(outlookMessage(undefined, 'x')).toBeNull();
    expect(pageToDraft({ title: 'Inbox - Sam Example - Outlook', url: 'https://outlook.live.com/mail/0/inbox', headings: ['Navigation pane', 'Inbox'] }, null)).toEqual({ title: 'Inbox - Sam Example - Outlook', url: 'https://outlook.live.com/mail/0/inbox', summary: '' });
  });

  it('does not mistake the To and Cc lines for the sender', () => {
    expect(outlookMessage(['Navigation pane', 'Inbox', 'Subject', 'To:a@b.c', 'Mon 1/5/2026 9:00 AM'], 'Inbox - x')).toEqual({ folder: 'Inbox', subject: 'Subject', from: '', when: 'Mon 1/5/2026 9:00 AM' });
  });
});

describe('the extension: pages that say nothing about themselves', () => {
  const post = 'https://www.reddit.com/r/newjersey/comments/1yv8jjx/norovirus_going_around/';

  it('knows a title that is only the site', () => {
    for (const t of ['reddit.com', 'www.reddit.com', 'Reddit', '', ' ', 'x']) expect(isGenericTitle(t, post), t).toBe(true);
    expect(isGenericTitle('Norovirus going around', post)).toBe(false);
    expect(isGenericTitle('Reddit is where people talk', post)).toBe(false);
  });

  it('uses the post\'s own heading when the title is only "reddit.com"', () => {
    const d = pageToDraft({ title: 'reddit.com', url: post, heading: 'Norovirus going around', description: '' }, null);
    expect(d.title).toBe('Norovirus going around');
  });

  it('reads the words in the address when the page has no heading either', () => {
    expect(pageToDraft({ title: 'reddit.com', url: post, heading: '' }, null)).toEqual({ title: 'Norovirus going around (r/newjersey)', url: post, summary: 'A post in r/newjersey on Reddit' });
    expect(pageToDraft({ title: '', url: 'https://example.com/news/how-to-cook-perfect-rice-12345' }, null).title).toBe('How to cook perfect rice');
  });

  it('never replaces a title that says something, and keeps the page\'s own description', () => {
    expect(pageToDraft({ title: 'Norovirus going around : newjersey', url: post, heading: 'Other', description: 'About it' }, null)).toEqual({ title: 'Norovirus going around : newjersey', url: post, summary: 'About it' });
    // A generic title means the page's metadata is the site's own tagline, so the address's summary wins; a selection still does.
    expect(pageToDraft({ title: 'reddit.com', url: post, heading: '', description: 'Tagline' }, null).summary).toBe('A post in r/newjersey on Reddit');
    expect(pageToDraft({ title: 'reddit.com', url: post, heading: '', description: 'Tagline', selection: 'Mine' }, null).summary).toBe('Mine');
  });

  it('leaves a bare site with nothing to go on as it was', () => {
    expect(pageToDraft({ title: 'reddit.com', url: 'https://www.reddit.com/', heading: '' }, null).title).toBe('reddit.com');
  });

  it('reads an address the same way the app does when something is shared to it', () => {
    for (const u of [post, 'https://www.reddit.com/r/selfhosted/s/AbCdEf1234', 'https://www.reddit.com/r/linuxmint/comments/1xu8gqa/mint_27_is_going_to_be_called_adrien/oabc/', 'https://www.reddit.com/user/spez', 'https://www.reddit.com/', 'https://example.com/news/how-to-cook-perfect-rice-12345', 'https://example.com/a', 'not a url']) {
      expect(describeLink(u), u).toEqual(appDescribeLink(u));
    }
  });
});
