import { describe, expect, it } from 'vitest';
import { parseShare } from '../src/lib/share';

const q = (o: Record<string, string>) => '?' + new URLSearchParams(o).toString();

describe('what the share sheet hands over', () => {
  it('takes a clean title and url as they come', () => {
    expect(parseShare(q({ title: 'A great video', url: 'https://youtu.be/abc' }))).toEqual({ url: 'https://youtu.be/abc', title: 'A great video', summary: '' });
  });

  it("finds the link in `text` when Chrome leaves `url` empty (it often does)", () => {
    const r = parseShare(q({ title: 'Some article', text: 'https://example.com/a?b=1' }));
    expect(r).toEqual({ url: 'https://example.com/a?b=1', title: 'Some article', summary: '' });
  });

  it('handles an app that sends "Title\\nURL" as text only (Reddit)', () => {
    const r = parseShare(q({ text: 'TIL octopuses have three hearts\nhttps://www.reddit.com/r/todayilearned/comments/abc/til/' }));
    expect(r.url).toBe('https://www.reddit.com/r/todayilearned/comments/abc/til/');
    expect(r.title).toBe('TIL octopuses have three hearts');
  });

  it('keeps extra words as the summary, and does not repeat the title there', () => {
    expect(parseShare(q({ title: 'Page', text: 'Worth reading for the third section https://example.com/x' })).summary).toBe('Worth reading for the third section');
    expect(parseShare(q({ title: 'Page', text: 'page https://example.com/x' })).summary).toBe('');
  });

  it('strips the punctuation a sentence puts after a link', () => {
    expect(parseShare(q({ text: 'read this (https://example.com/a).' })).url).toBe('https://example.com/a');
    expect(parseShare(q({ text: 'see https://example.com/a, then' })).url).toBe('https://example.com/a');
  });

  it('falls back to the site name when there is no title at all', () => {
    expect(parseShare(q({ url: 'https://news.example.org/story' })).title).toBe('news.example.org');
  });

  it('never accepts a link that would run code or read a file', () => {
    for (const bad of ['javascript:alert(1)', 'data:text/html,x', 'file:///etc/passwd', 'ftp://example.com/x', 'https://user:pw@example.com/']) {
      const r = parseShare(q({ title: 'x', url: bad }));
      expect(r.url, bad).toBe('');
    }
  });

  it('still saves shared words that contain no link, as a plain note-to-self', () => {
    const r = parseShare(q({ text: 'remember to look into this' }));
    expect(r).toEqual({ url: '', title: 'remember to look into this', summary: '' });
  });

  it('copes with nothing at all, and with very long text', () => {
    expect(parseShare('')).toEqual({ url: '', title: '', summary: '' });
    expect(parseShare(q({ title: 'x'.repeat(900), url: 'https://example.com/' })).title.length).toBe(500);
  });
});
