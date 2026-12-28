// The popup: shows the page, asks which list, saves it through the ToDone API.
// There is no background script and no broad permission: it reads the current
// page only when you click the button (activeTab), and talks to the one server
// you connected it to.
import { buildPayload, isOlder, isSavable, normalizeServer, pageToDraft, pickCategory, planSave } from './lib.js';

const app = document.getElementById('app');
const store = chrome.storage.local;

/** Runs inside the page: what it says about itself. Self-contained (it is serialised into the tab). */
function extractPage() {
  const meta = (sel) => document.querySelector(sel)?.getAttribute('content')?.trim() || '';
  let url = location.href;
  const canon = document.querySelector('link[rel="canonical"]')?.href;
  try {
    // Single-page sites (Reddit) leave the canonical link of the page they loaded first, often just the site's root:
    // that is no use when the address bar says which post this is.
    const c = canon ? new URL(canon) : null;
    if (c && c.origin === location.origin && !(c.pathname === '/' && location.pathname !== '/')) url = canon;
  } catch {
    /* keep location.href */
  }
  // Outlook on the web: its page title is only the folder, and the subject is in a heading, so hand those over
  // (lib.js outlookMessage picks the subject out of them).
  let headings;
  if (['outlook.live.com', 'outlook.office.com', 'outlook.office365.com'].includes(location.hostname)) {
    headings = [...document.querySelectorAll('[role="heading"], h1, h2')].slice(0, 40).map((h) => (h.textContent || '').trim().slice(0, 300));
  }
  // The page's own main heading, for pages whose title says nothing: Reddit's post element carries the post's title
  // in an attribute; any other page has its first h1.
  const heading = (document.querySelector('shreddit-post')?.getAttribute('post-title') || document.querySelector('h1')?.textContent || '').trim().slice(0, 500);
  return {
    heading,
    headings,
    title: meta('meta[property="og:title"]') || document.title,
    url,
    description: meta('meta[property="og:description"]') || meta('meta[name="description"]') || meta('meta[name="twitter:description"]'),
    selection: String(getSelection() ?? '').trim(),
  };
}

function el(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === 'class') e.className = v;
    else if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (v !== false && v !== undefined) e.setAttribute(k, v === true ? '' : v);
  }
  for (const k of kids.flat()) e.append(k instanceof Node ? k : document.createTextNode(String(k)));
  return e;
}

const header = () => el('h1', {}, el('img', { src: 'icons/icon-48.png', alt: '' }), 'Save to ToDone');
const show = (...nodes) => app.replaceChildren(...nodes);
const message = (cls, text) => el('p', { class: 'msg ' + cls }, text);

async function api(cfg, method, path, body) {
  let res;
  try {
    res = await fetch(cfg.server + path, {
      method,
      headers: { Authorization: 'Bearer ' + cfg.token, ...(body ? { 'Content-Type': 'application/json' } : {}) },
      body: body ? JSON.stringify(body) : undefined,
      cache: 'no-store',
    });
  } catch {
    throw Object.assign(new Error("Can't reach " + cfg.server + '. Are you on the home network or connected?'), { kind: 'network' });
  }
  const text = await res.text();
  let data = {};
  try {
    data = JSON.parse(text);
  } catch {
    /* not JSON */
  }
  if (res.status === 401) throw Object.assign(new Error('This connection code no longer works.'), { kind: 'auth' });
  if (!res.ok) throw Object.assign(new Error(data.error || 'The server said ' + res.status), { kind: 'http', status: res.status });
  return data;
}

async function defaultServer() {
  try {
    const r = await fetch(chrome.runtime.getURL('config.json'));
    return normalizeServer((await r.json()).server);
  } catch {
    return ''; // loaded from a folder with no config.json
  }
}

// ---------------------------------------------------------------- connecting

async function connectScreen(note) {
  const server = el('input', { id: 'server', value: (await store.get('server')).server || (await defaultServer()), placeholder: 'https://todone.example.org', autocomplete: 'off' });
  const code = el('input', { id: 'code', placeholder: 'tdn_…', autocomplete: 'off', spellcheck: 'false' });
  const status = el('div');
  const go = el('button', {
    onclick: async () => {
      const origin = normalizeServer(server.value);
      const token = code.value.trim();
      if (!origin || !token) return status.replaceChildren(message('err', 'Enter the address and the connection code.'));
      go.disabled = true;
      status.replaceChildren(message('ok', 'Connecting…'));
      try {
        // Needed so the extension may talk to this one server (the browser asks you).
        const granted = await chrome.permissions.request({ origins: [origin + '/*'] });
        if (!granted) throw Object.assign(new Error('Permission to reach ' + origin + ' was not granted.'), { kind: 'perm' });
        await api({ server: origin, token }, 'GET', '/api/capture/targets');
        await store.set({ server: origin, token });
        await main();
      } catch (e) {
        go.disabled = false;
        status.replaceChildren(message('err', e.message));
      }
    },
  }, 'Connect');
  show(
    header(),
    note ? message('warn', note) : el('p', { class: 'small' }, 'In ToDone, open Settings, then Connected apps, to make a connection code.'),
    el('div', { class: 'row' }, el('label', { for: 'server' }, 'ToDone address'), server),
    el('div', { class: 'row' }, el('label', { for: 'code' }, 'Connection code'), code),
    go,
    status,
  );
}

// -------------------------------------------------------------------- saving

async function main() {
  const cfg = await store.get(['server', 'token', 'lastList', 'lastCategories']);
  if (!cfg.server || !cfg.token) return connectScreen();

  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  if (!tab || !isSavable(tab.url)) {
    return show(header(), message('warn', 'This kind of page can’t be saved. Open an ordinary web page and try again.'), disconnectRow(cfg));
  }
  let page = null;
  try {
    [{ result: page }] = await chrome.scripting.executeScript({ target: { tabId: tab.id }, func: extractPage });
  } catch {
    /* a page we may not read (e.g. a PDF): fall back to the tab's own title and address */
  }
  const draft = pageToDraft(page, tab);

  let reply;
  try {
    reply = await api(cfg, 'GET', '/api/capture/targets');
  } catch (e) {
    return e.kind === 'auth' ? connectScreen(e.message + ' Make a new one in ToDone and enter it here.') : show(header(), message('err', e.message), disconnectRow(cfg));
  }
  const lists = reply.lists;
  const plan = planSave(reply, cfg.lastList);

  // A default list is chosen and the person does not want to be asked: put it there and get out of the way.
  if (plan.mode === 'quick') {
    try {
      const categoryId = pickCategory(lists.find((l) => l.id === plan.listId), cfg.lastCategories);
      const r = await api(cfg, 'POST', '/api/capture', buildPayload(draft, { listId: plan.listId, categoryId }));
      return savedScreen(cfg, r, draft);
    } catch (e) {
      if (e.kind === 'auth') return connectScreen(e.message + ' Make a new one in ToDone and enter it here.');
      /* anything else: fall through to the form, with the problem shown, so it can still be saved by hand */
      setTimeout(() => app.prepend(message('err', 'Could not save it straight to your default list: ' + e.message)), 0);
    }
  }

  const title = el('input', { id: 'title', value: draft.title, maxlength: '500' });
  const summary = el('textarea', { id: 'summary', maxlength: '10000', placeholder: 'Why you want to come back to it' }, draft.summary);
  const NEW = '__new__';
  const pick = el('select', { id: 'list' },
    ...lists.map((l) => el('option', { value: l.id, selected: l.id === plan.selected }, l.name)),
    el('option', { value: NEW, selected: lists.length === 0 }, '＋ New list…'));
  const newName = el('input', { id: 'newlist', placeholder: 'e.g. Watch later', maxlength: '200', hidden: true });
  // The list's categories (when it has any), starting where the last save there went, or in Look at later.
  const category = el('select', { id: 'category' });
  const categoryRow = el('div', { class: 'row' }, el('label', { for: 'category' }, 'Category'), category);
  const sync = () => {
    newName.hidden = pick.value !== NEW;
    const list = lists.find((l) => l.id === pick.value);
    const cats = list?.categories ?? [];
    const chosen = pickCategory(list, cfg.lastCategories);
    category.replaceChildren(
      el('option', { value: '', selected: chosen === '' }, 'No category'),
      ...cats.map((c) => el('option', { value: c.id, selected: c.id === chosen }, c.name)));
    categoryRow.hidden = cats.length === 0;
  };
  pick.addEventListener('change', sync);
  sync();
  const status = el('div');
  const save = el('button', {
    onclick: async () => {
      const creating = pick.value === NEW;
      if (creating && !newName.value.trim()) return status.replaceChildren(message('err', 'Name the new list.'));
      save.disabled = true;
      status.replaceChildren(message('ok', 'Saving…'));
      try {
        const r = await api(cfg, 'POST', '/api/capture', buildPayload({ ...draft, title: title.value, summary: summary.value }, creating ? { newList: newName.value } : { listId: pick.value, categoryId: category.value }));
        cfg.lastCategories = { ...(cfg.lastCategories ?? {}), ...(creating ? {} : { [r.listId]: category.value }) };
        await store.set({ lastList: r.listId, lastCategories: cfg.lastCategories });
        status.replaceChildren(message('ok', (r.duplicate ? 'Already in “' : 'Saved to “') + r.listName + '”' + (r.category && !r.duplicate ? ' · ' + r.category : '') + '.' + (r.duplicate ? '' : ' ✓')));
        save.disabled = false; // saving again is harmless: the server never adds the same page twice
        if (!r.duplicate) setTimeout(() => window.close(), 1200);
      } catch (e) {
        save.disabled = false;
        status.replaceChildren(message('err', e.message));
      }
    },
  }, 'Save');

  show(
    header(),
    el('div', { class: 'row' }, el('label', { for: 'title' }, 'Title'), title, el('p', { class: 'url', title: draft.url }, draft.url)),
    el('div', { class: 'row' }, el('label', { for: 'summary' }, 'Summary'), summary),
    el('div', { class: 'row' }, el('label', { for: 'list' }, 'Save to'), pick, newName),
    categoryRow,
    save,
    status,
    disconnectRow(cfg),
  );
  checkForUpdate(cfg);
}

/** Shown after saving straight to the default list: what happened, then the popup closes by itself. */
function savedScreen(cfg, r, draft) {
  let timer = setTimeout(() => window.close(), 1500);
  // Hold still while the pointer is over it, so the link below can be reached.
  app.addEventListener('mouseenter', () => clearTimeout(timer));
  app.addEventListener('mouseleave', () => (timer = setTimeout(() => window.close(), 1500)));
  show(
    header(),
    el('div', { class: 'saved' },
      el('p', { class: 'msg ok' }, (r.duplicate ? 'Already in “' : 'Saved to “') + r.listName + '”' + (r.category && !r.duplicate ? ' · ' + r.category : '') + (r.duplicate ? '.' : ' ✓')),
      el('p', { class: 'url', title: draft.url }, draft.title || draft.url),
      el('button', { class: 'quiet', onclick: () => chrome.tabs.create({ url: cfg.server + '/#/connect' }) }, 'Change where saved things go')),
    disconnectRow(cfg),
  );
  checkForUpdate(cfg);
}

function disconnectRow(cfg) {
  return el('div', { class: 'foot' },
    el('p', { class: 'small' }, cfg.server.replace(/^https?:\/\//, '')),
    el('button', { class: 'quiet', onclick: async () => { await store.remove(['token']); await connectScreen(); } }, 'Disconnect'));
}

/** Tell the person when the server has a newer extension (they install it themselves; there is no store). */
async function checkForUpdate(cfg) {
  try {
    const mine = chrome.runtime.getManifest().version;
    const r = await fetch(cfg.server + '/extension/manifest.json', { cache: 'no-store' });
    const latest = (await r.json()).version;
    if (latest && isOlder(mine, latest)) {
      app.prepend(el('p', { class: 'msg warn' }, 'A newer version (' + latest + ') is available. ', el('a', { href: cfg.server + '/extension.zip', target: '_blank' }, 'Download it'), ', replace the folder’s files, then reload it in chrome://extensions.'));
    }
  } catch {
    /* offline or not reachable: skip */
  }
}

main().catch((e) => show(header(), message('err', e.message)));
