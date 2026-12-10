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
  const title = tidy(page?.title || tab?.title || '', 500);
  const url = page?.url || tab?.url || '';
  const summary = tidy(page?.selection || page?.description || '', 1500);
  return { title, url, summary };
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
