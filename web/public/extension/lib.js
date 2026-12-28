// Pure helpers for the popup, kept separate so they can be unit tested
// (web/tests/extension.test.ts). No browser APIs in here.

/** "todone.example.org", "http://192.168.1.5:8110/" -> "https://todone.example.org". '' if unusable. */
export function normalizeServer(input) {
  let s = String(input ?? '').trim();
  if (!s) return '';
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(s) && !/^https?:\/\//i.test(s)) return ''; // ftp://, file://, ...
  if (!/^https?:\/\//i.test(s)) s = 'https://' + s;
  try {
    const u = new URL(s);
    if ((u.protocol !== 'https:' && u.protocol !== 'http:') || !u.hostname) return '';
    return u.origin;
  } catch {
    return '';
  }
}

/** True if a is an older version than b ("1.0.0" < "1.0.1"). */
export function isOlder(a, b) {
  const pa = String(a).split('.').map((n) => parseInt(n, 10) || 0);
  const pb = String(b).split('.').map((n) => parseInt(n, 10) || 0);
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const x = pa[i] ?? 0;
    const y = pb[i] ?? 0;
    if (x !== y) return x < y;
  }
  return false;
}

/** Only ordinary web pages can be saved (not chrome://, the web store, a new tab, a file). */
export function isSavable(url) {
  try {
    const u = new URL(url);
    return (u.protocol === 'https:' || u.protocol === 'http:') && u.hostname !== '' && u.hostname !== 'chromewebstore.google.com' && !(u.hostname === 'chrome.google.com' && u.pathname.startsWith('/webstore'));
  } catch {
    return false;
  }
}

/** Squash whitespace and cap the length, for a title or a summary. */
export function tidy(text, max) {
  const s = String(text ?? '').replace(/\s+/g, ' ').trim();
  return s.length > max ? s.slice(0, max - 1).trimEnd() + '…' : s;
}

/**
 * What to save from what the page says about itself. A selection beats the
 * page's own description (it is what the person actually cared about).
 */
export function pageToDraft(page, tab) {
  const mail = outlookMessage(page?.headings, page?.title || tab?.title || '');
  const url = outlookDeepLink(page?.url || tab?.url || '');
  let title = tidy(mail ? (mail.folder ? `${mail.folder}: ${mail.subject}` : mail.subject) : page?.title || tab?.title || '', 500);
  const sent = mail ? [mail.from ? 'From ' + mail.from : '', mail.when].filter(Boolean).join(' · ') : '';
  let summary = tidy(page?.selection || sent || page?.description || '', 1500);
  // Some pages say nothing useful about themselves (Reddit's can be just "reddit.com"): then the page's own main
  // heading, then what the address spells out. Never replaces a title that says something.
  if (!mail && isGenericTitle(title, url)) {
    const heading = tidy(page?.heading || '', 500);
    const said = describeLink(url);
    const better = !isGenericTitle(heading, url) ? heading : said?.title || '';
    if (better) title = better;
    if (said?.summary && !page?.selection) summary = said.summary;
  }
  return { title, url, summary };
}

/** A title that is only the site's name ("reddit.com", "www.reddit.com", "Reddit") or nothing: no use as a task. */
export function isGenericTitle(title, url) {
  const t = String(title ?? '').trim().toLowerCase().replace(/^www\./, '');
  if (t.length < 3) return true;
  try {
    const host = new URL(url).hostname.toLowerCase().replace(/^www\./, '');
    const brand = host.split('.').slice(-2, -1)[0] ?? host;
    return t === host || t === brand;
  } catch {
    return false;
  }
}

const clean = (s) => String(s).replace(/\s+/g, ' ').trim();
const words = (slug) => {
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
 * What the address alone says about the page: Reddit's has the subreddit and a slug of the post's title, and many
 * sites end in a slug of the article's. The same rules as the app's own (web/src/lib/share.ts, which a test keeps
 * this in step with); nothing is fetched.
 */
export function describeLink(url) {
  let u;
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
  const last = seg[seg.length - 1] ?? '';
  const slug = words(last.replace(/[-_]?\d{4,}$/, ''));
  const wordCount = slug.split(' ').filter((w) => /[a-z]{2,}/i.test(w)).length;
  if (wordCount >= 3 && slug.length >= 14 && !/^\d+$/.test(slug)) return { title: slug, summary: '' };
  return null;
}

const OUTLOOK_HOSTS = new Set(['outlook.live.com', 'outlook.office.com', 'outlook.office365.com']);

/**
 * Outlook on the web shows an open message at an address of its own (/mail/inbox/id/...), but that address only works
 * inside an Outlook that is already open: pasted into a new tab it lands on the inbox. The older link below is the one
 * made for opening a particular message from anywhere, with the same message id, so that is what gets saved.
 * Any other address is returned as it was.
 */
export function outlookDeepLink(url) {
  try {
    const u = new URL(url);
    if (!OUTLOOK_HOSTS.has(u.hostname)) return url;
    const m = /^\/mail\/(?:\d+\/)?[^/]+\/id\/([^/]+)$/.exec(u.pathname);
    if (!m) return url;
    // The id stays as Outlook wrote it (already percent-encoded in the address): reading it back out of pathname
    // keeps that, where decoding and re-encoding could change it.
    return u.origin + '/owa/?ItemID=' + m[1] + '&exvsurl=1&viewmodel=ReadMessageItem';
  } catch {
    return url;
  }
}

const FOLDERS = new Set(['navigation pane', 'inbox', 'sent items', 'drafts', 'deleted items', 'junk email', 'archive', 'notes', 'favorites', 'folders', 'conversation history']);

/**
 * The subject, sender and time of the message open in Outlook's reading pane, from the page's headings (what
 * extractPage collects on an Outlook page): the subject is the heading after the folder's name, then the sender, then
 * the To/Cc lines and the time. null when it does not look like a message is open, so the page's own title is used.
 */
export function outlookMessage(headings, docTitle) {
  if (!Array.isArray(headings)) return null;
  // Outlook puts an icon character (a private-use glyph) and sometimes zero-width marks inside headings, so the folder
  // heading reads "Inbox\uF15C": strip them, or the folder is mistaken for the subject.
  const list = headings.map((h) => String(h ?? '').replace(/[\p{Co}\u200B-\u200F\u2060\uFEFF]/gu, '').replace(/\s+/g, ' ').trim()).filter(Boolean);
  const folder = String(docTitle ?? '').split(' - ')[0].trim().toLowerCase();
  let at = list.findIndex((h) => h.toLowerCase() === folder && FOLDERS.has(folder));
  if (at < 0) at = list.findIndex((h) => !FOLDERS.has(h.toLowerCase())) - 1;
  // The folder name can be listed twice in a row (the folder list, then the folder the open message is in).
  while (list[at + 1] && FOLDERS.has(list[at + 1].toLowerCase())) at++;
  const subject = list[at + 1];
  if (at < -1 || !subject) return null;
  const rest = list.slice(at + 2);
  const from = rest[0] && !/^(to|cc|bcc):/i.test(rest[0]) ? rest[0] : '';
  const when = rest.find((h) => /\b\d{1,2}:\d{2}\b/.test(h) && !/^(to|cc|bcc):/i.test(h)) ?? '';
  const name = String(docTitle ?? '').split(' - ')[0].trim();
  return { folder: FOLDERS.has(name.toLowerCase()) ? name : '', subject, from, when };
}

/** The request body for POST /api/capture. Exactly one of listId / newList; a category only goes with a list. */
export function buildPayload(draft, choice) {
  const body = { url: draft.url, title: draft.title, summary: draft.summary };
  if (choice.newList && choice.newList.trim()) body.newList = choice.newList.trim();
  else {
    body.listId = choice.listId;
    if (choice.categoryId) body.categoryId = choice.categoryId;
  }
  return body;
}

/**
 * The category a save into `list` (one entry of GET /api/capture/targets, with its categories) starts in: what the
 * person chose there last time (including "no category", the empty string), else "Look at later" if the list has one,
 * else none. `lastCategories` maps a list id to the category id chosen last. A remembered category that has since been
 * deleted does not count.
 */
export function pickCategory(list, lastCategories) {
  const cats = Array.isArray(list?.categories) ? list.categories : [];
  const last = lastCategories && list && Object.prototype.hasOwnProperty.call(lastCategories, list.id) ? lastCategories[list.id] : undefined;
  if (last === '') return '';
  if (last && cats.some((c) => c.id === last)) return last;
  return cats.find((c) => String(c.name).trim().toLowerCase() === 'look at later')?.id ?? '';
}

/**
 * What the popup should do once it knows the lists. `reply` is GET /api/capture/targets: the lists, and the person's
 * choice for where saved things go (set in ToDone, under Settings), which the phone's share
 * sheet follows too. With a default list and no wish to be asked, the page is saved straight there; otherwise the
 * person picks, with the default (or the list used last time) already chosen.
 */
export function planSave(reply, lastList) {
  const lists = Array.isArray(reply?.lists) ? reply.lists : [];
  const has = (id) => !!id && lists.some((l) => l.id === id);
  const def = has(reply?.defaultList) ? reply.defaultList : '';
  if (def && reply?.ask !== true) return { mode: 'quick', listId: def, selected: def };
  return { mode: 'form', listId: '', selected: def || (has(lastList) ? lastList : '') };
}
