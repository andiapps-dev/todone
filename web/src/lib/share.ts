// What the phone's share sheet hands us. Android Chrome and most apps share
// through the Web Share Target: ToDone is opened at /share with title, text and
// url in the query string. They are filled in inconsistently: Chrome often puts
// the address in `text` and leaves `url` empty; Reddit's app sends "Title\nURL";
// some apps send only a sentence. This works out the link and a title from
// whatever arrived. Pure, so it is unit tested.

export interface SharePayload {
  /** The shared address, or '' if none was found (then it is saved as a plain task). */
  url: string;
  title: string;
  /** Any extra words that came with it, kept as the task's notes. */
  summary: string;
}

const URL_RE = /https?:\/\/[^\s<>"']+/i;

function isHttp(s: string): boolean {
  try {
    const u = new URL(s);
    return (u.protocol === 'http:' || u.protocol === 'https:') && u.hostname !== '' && u.username === '' && u.password === '';
  } catch {
    return false;
  }
}

/** Drop the punctuation a sentence puts after a link: "see https://x.com/a)." */
function tidy(url: string): string {
  return url.replace(/[.,;:!?)\]}'"]+$/, '');
}

function findUrl(s: string): string {
  const m = URL_RE.exec(s);
  if (!m) return '';
  const u = tidy(m[0]);
  return isHttp(u) ? u : '';
}

const clean = (s: string): string => s.replace(/\s+/g, ' ').trim();

export function parseShare(search: string): SharePayload {
  const q = new URLSearchParams(search);
  const rawTitle = (q.get('title') ?? '').trim();
  const rawText = (q.get('text') ?? '').trim();
  const rawUrl = (q.get('url') ?? '').trim();

  const url = isHttp(rawUrl) ? rawUrl : findUrl(rawUrl) || findUrl(rawText) || findUrl(rawTitle);

  // Take the link out of the words around it.
  const without = (s: string): string => clean(url ? s.split(url).join(' ') : s);
  const title = without(rawTitle);
  const text = without(rawText);

  let t = title;
  let summary = '';
  if (!t) t = text; // an app that sent only "Look at this https://..."
  else if (text && text.toLowerCase() !== title.toLowerCase()) summary = text; // the words that came with it
  if (!t && url) {
    try {
      t = new URL(url).hostname;
    } catch {
      /* keep empty */
    }
  }
  if (t.length > 500) t = t.slice(0, 500);
  if (summary.length > 10000) summary = summary.slice(0, 10000);
  return { url, title: t, summary };
}

/** The form a shared link is kept in: without its #fragment (a place within the page, not another page). */
export function canonicalLink(url: string): string {
  try {
    const u = new URL(url);
    u.hash = '';
    return u.href;
  } catch {
    return url;
  }
}

/** The site a link is on, for showing as "reddit.com" (without a leading www.). */
export function hostOf(url: string): string {
  try {
    return new URL(url).hostname.replace(/^www\./, '');
  } catch {
    return url;
  }
}
