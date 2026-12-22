// What the phone's share sheet hands us. Android Chrome and most apps share
// through the Web Share Target: ToDone is opened at /share with title, text and
// url in the query string. They are filled in inconsistently: Chrome often puts
// the address in `text` and leaves `url` empty; Reddit's app sends "Title\nURL";
// some apps send only a sentence. This works out the link and a title from
// whatever arrived. Pure, so it is unit tested.
import { linkUrl } from './schema';

export interface SharePayload {
  /** The shared address, or '' if none was found (then it is saved as a plain task). */
  url: string;
  title: string;
  /** Any extra words that came with it, kept as the task's notes. */
  summary: string;
  /** How many files came with it (kept by the service worker until the person says where they go); absent for none. */
  files?: number;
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

// Tracking added by "share" buttons: it makes the same page look different every time it is shared, which also
// defeats "this link is already saved". None of it changes what the page is.
const TRACKING = /^(utm_.+|fbclid|gclid|igshid|share_id|correlation_id|ref_campaign|ref_source|\$deep_link|mc_cid|mc_eid)$/i;

/** The address without tracking parameters (everything else, including the #fragment, is left as it was). */
export function stripTracking(url: string): string {
  try {
    const u = new URL(url);
    const drop = [...u.searchParams.keys()].filter((k) => TRACKING.test(k));
    if (drop.length === 0) return url;
    for (const k of drop) u.searchParams.delete(k);
    return u.href;
  } catch {
    return url;
  }
}

const words = (slug: string): string => {
  let t = slug;
  try {
    t = decodeURIComponent(slug);
  } catch {
    /* keep it as it came */
  }
  t = clean(t.replace(/[-_+]+/g, ' ').replace(/\.[a-z0-9]{2,5}$/i, ''));
  return t ? t[0].toUpperCase() + t.slice(1) : '';
};

/**
 * What can be read from the address alone, for a share that came with no title (Reddit's app, for one, sends only
 * the link). Nothing is fetched: this is the part of the address that names the page. Reddit puts the subreddit and
 * a slug of the post's title in it; other sites often put a slug of the article's title in the last segment.
 */
export function describeLink(url: string): { title: string; summary: string } | null {
  let u: URL;
  try {
    u = new URL(url);
  } catch {
    return null;
  }
  const host = u.hostname.replace(/^www\./, '').toLowerCase();
  const seg = u.pathname.split('/').filter(Boolean);

  if (/(^|\.)reddit\.com$/.test(host)) {
    const sub = seg[0]?.toLowerCase() === 'r' || seg[0]?.toLowerCase() === 'user' || seg[0]?.toLowerCase() === 'u' ? seg[1] : '';
    const where = seg[0]?.toLowerCase() === 'r' ? `r/${sub}` : sub ? `u/${sub}` : '';
    if (seg[0]?.toLowerCase() === 'r' && sub) {
      if (seg[2] === 'comments') {
        const post = words(seg[4] ?? '');
        const isComment = !!seg[5];
        if (post) return { title: `${post} (${where})`, summary: `${isComment ? 'A comment on a post' : 'A post'} in ${where} on Reddit` };
        return { title: `Reddit post in ${where}`, summary: `A post in ${where} on Reddit` };
      }
      if (seg[2] === 's') return { title: `Reddit post in ${where}`, summary: `A post in ${where} on Reddit` };
      return { title: `${where} on Reddit`, summary: '' };
    }
    if (where) return { title: `${where} on Reddit`, summary: '' };
    return null;
  }

  // Any other site: a long, wordy last segment is usually the article's title ("how-to-cook-rice-1234").
  const last = seg[seg.length - 1] ?? '';
  const slug = words(last.replace(/[-_]?\d{4,}$/, '')); // drop a trailing id
  const wordCount = slug.split(' ').filter((w) => /[a-z]{2,}/i.test(w)).length;
  if (wordCount >= 3 && slug.length >= 14 && !/^\d+$/.test(slug)) return { title: slug, summary: '' };
  return null;
}

export function parseShare(search: string): SharePayload {
  const q = new URLSearchParams(search);
  const rawTitle = (q.get('title') ?? '').trim();
  const rawText = (q.get('text') ?? '').trim();
  const rawUrl = (q.get('url') ?? '').trim();

  const found = isHttp(rawUrl) ? rawUrl : findUrl(rawUrl) || findUrl(rawText) || findUrl(rawTitle);
  const url = found ? stripTracking(found) : '';

  // Take the link out of the words around it.
  const without = (s: string): string => clean(found ? s.split(found).join(' ') : s);
  const title = without(rawTitle);
  const text = without(rawText);

  let t = title;
  let summary = '';
  if (!t) t = text; // an app that sent only "Look at this https://..."
  else if (text && text.toLowerCase() !== title.toLowerCase()) summary = text; // the words that came with it
  if (!t && url) {
    // No title came with it: work what we can out of the address itself, then fall back to the site's name.
    const d = describeLink(url);
    if (d) {
      t = d.title;
      if (!summary) summary = d.summary;
    } else {
      try {
        t = new URL(url).hostname;
      } catch {
        /* keep empty */
      }
    }
  }
  if (t.length > 500) t = t.slice(0, 500);
  if (summary.length > 10000) summary = summary.slice(0, 10000);
  const files = Math.min(10, Math.max(0, Math.floor(Number(q.get('files'))) || 0));
  return files > 0 ? { url, title: t, summary, files } : { url, title: t, summary };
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

/** Whether a link is a web address (opens in a new tab), as opposed to a link into another app. */
export const isWebLink = (url: string): boolean => /^https?:\/\//i.test(url);

/** Apps whose scheme is not self-explanatory. */
const APP_NAMES: Record<string, string> = { nn: 'Notesnook' };

/** What to call a link on screen: the site for a web address ("reddit.com"), the app for a link into one ("Notesnook"). */
export function linkLabel(url: string): string {
  if (isWebLink(url)) return hostOf(url);
  const scheme = /^([a-z][a-z0-9+.-]*):/i.exec(url)?.[1].toLowerCase();
  return (scheme && APP_NAMES[scheme]) || (scheme ? `${scheme}://` : url);
}

/**
 * A link someone typed or pasted by hand, made ready to save: "www.reddit.com/r/x" gets https://, tracking
 * parameters are dropped, and anything that is not a web address comes back as null.
 */
export function normalizeLink(typed: string): string | null {
  let t = typed.trim();
  if (t === '' || /\s/.test(t)) return null;
  const hasScheme = /^[a-z][a-z0-9+.-]*:/i.test(t) && !/^[^/:]+:\d+(\/|$)/.test(t); // "host:8080" is a port, not a scheme
  // A link into another app (nn://note/123) is kept exactly as typed, if it is one that is safe to keep; mailto:,
  // javascript: and the rest are refused.
  if (hasScheme && !/^https?:\/\//i.test(t)) return linkUrl(t) === null ? t : null;
  if (!hasScheme) t = `https://${t}`;
  let u: URL;
  try {
    u = new URL(t);
  } catch {
    return null;
  }
  if ((u.protocol !== 'http:' && u.protocol !== 'https:') || !u.hostname.includes('.')) return null;
  return stripTracking(u.toString());
}
