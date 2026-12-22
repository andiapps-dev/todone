import { describe, expect, it } from 'vitest';
import { canonicalLink, describeLink, hostOf, parseShare, stripTracking } from '../src/lib/share';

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

describe('when the share comes with nothing but a link', () => {
  const only = (url: string) => parseShare(q({ text: url }));

  it('reads the post title and subreddit out of a Reddit address', () => {
    const r = only('https://www.reddit.com/r/aww/comments/1abc23/my_cat_found_a_box_and_refuses_to_leave/');
    expect(r.title).toBe('My cat found a box and refuses to leave (r/aww)');
    expect(r.summary).toBe('A post in r/aww on Reddit');
  });

  it('knows a comment from a post', () => {
    const r = only('https://www.reddit.com/r/aww/comments/1abc23/my_cat_found_a_box/k9x8y7z/');
    expect(r.summary).toBe('A comment on a post in r/aww on Reddit');
  });

  it("handles Reddit's newer share links, which carry no title, by naming the subreddit", () => {
    const r = only('https://www.reddit.com/r/AskReddit/s/AbCdEf1234');
    expect(r.title).toBe('Reddit post in r/AskReddit');
    expect(r.summary).toBe('A post in r/AskReddit on Reddit');
  });

  it('names a subreddit or a user page, and the other Reddit hosts', () => {
    expect(only('https://old.reddit.com/r/selfhosted/').title).toBe('r/selfhosted on Reddit');
    expect(only('https://www.reddit.com/user/spez').title).toBe('u/spez on Reddit');
    expect(only('https://m.reddit.com/r/aww/comments/1/a_title_here/').title).toBe('A title here (r/aww)');
  });

  it('falls back to the site when there is nothing in a Reddit address to read', () => {
    expect(only('https://www.reddit.com/').title).toBe('www.reddit.com');
    expect(only('https://redd.it/abc123').title).toBe('redd.it');
  });

  it('removes share tracking, so the same page shared twice is the same link', () => {
    const a = only('https://www.reddit.com/r/aww/comments/1abc23/my_cat_found_a_box/?utm_source=share&utm_medium=android_app&utm_name=androidcss&utm_term=1&utm_content=share_button');
    expect(a.url).toBe('https://www.reddit.com/r/aww/comments/1abc23/my_cat_found_a_box/');
    expect(only('https://example.com/a?id=7&utm_campaign=x&fbclid=zzz#frag').url).toBe('https://example.com/a?id=7#frag'); // real parameters stay
    expect(only('https://example.com/a?id=7').url).toBe('https://example.com/a?id=7');
  });

  it('still takes the link out of the title when the link had tracking on it', () => {
    const r = parseShare(q({ text: 'Neat find https://example.com/post/some-long-article-title-here?utm_source=share' }));
    expect(r.url).toBe('https://example.com/post/some-long-article-title-here');
    expect(r.title).toBe('Neat find');
  });

  it('reads a wordy last part of an address as the title of the page', () => {
    expect(only('https://example.com/2026/11/how-to-cook-perfect-rice-every-time').title).toBe('How to cook perfect rice every time');
    expect(only('https://example.com/blog/how_to_cook_rice-12345678').title).toBe('How to cook rice');
    expect(only('https://example.com/articles/Caf%C3%A9-au-lait-recipe-guide.html').title).toBe('Café au lait recipe guide');
  });

  it('does not invent a title from something that is not words', () => {
    for (const u of ['https://example.com/', 'https://example.com/watch?v=abc', 'https://example.com/item/48213377', 'https://example.com/a/b/c', 'https://youtu.be/dQw4w9WgXcQ']) {
      expect(only(u).title, u).toBe(new URL(u).hostname);
    }
  });

  it('never overrides a title or words the sharing app did send', () => {
    const r = parseShare(q({ title: 'Real title', url: 'https://www.reddit.com/r/aww/comments/1abc23/my_cat_found_a_box/' }));
    expect(r.title).toBe('Real title');
    expect(r.summary).toBe('');
  });
});

describe('the corners of link handling', () => {
  it('leaves an address with no tracking, or that cannot be read, as it was', () => {
    expect(stripTracking('https://example.org/a?x=1')).toBe('https://example.org/a?x=1');
    expect(stripTracking('not a url')).toBe('not a url');
    expect(canonicalLink('not a url')).toBe('not a url');
    expect(hostOf('not a url')).toBe('not a url');
    expect(describeLink('not a url')).toBeNull();
  });
  it('describes Reddit links that have no readable title, and says nothing of ones it cannot place', () => {
    expect(describeLink('https://www.reddit.com/r/cooking/comments/abc123/')).toEqual({ title: 'Reddit post in r/cooking', summary: 'A post in r/cooking on Reddit' });
    expect(describeLink('https://www.reddit.com/r/cooking/s/AbCdEf')).toEqual({ title: 'Reddit post in r/cooking', summary: 'A post in r/cooking on Reddit' });
    expect(describeLink('https://www.reddit.com/')).toBeNull();
  });
  it('cuts an overlong shared summary', () => {
    const p = parseShare('?url=https%3A%2F%2Fexample.org%2F&text=' + 'x'.repeat(12000));
    expect(p.summary.length).toBeLessThanOrEqual(10000);
  });

  it('counts the files that came with it (at most ten), and says nothing when there are none', () => {
    expect(parseShare('?files=2&title=x')).toEqual({ url: '', title: 'x', summary: '', files: 2 });
    expect(parseShare('?files=99').files).toBe(10);
    expect(parseShare('?files=-1').files).toBeUndefined();
    expect(parseShare('?files=abc').files).toBeUndefined();
    expect('files' in parseShare('?title=x')).toBe(false);
  });
});
