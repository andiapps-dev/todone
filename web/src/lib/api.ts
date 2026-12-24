// Thin client for the ToDone HTTP API (docs/API.md). Errors are classified so
// the engine can tell "you are offline" from "you must sign in again" from
// "the server refused this".

import type { AdminUser } from './admin';
import type { Change, FieldState } from './types';
import type { HistoryPage } from './history';

export class AuthError extends Error {
  constructor() {
    super('not signed in');
  }
}
export class NetworkError extends Error {}
export class HttpError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

export interface ChangeResult {
  type: string;
  id: string;
  ok: boolean;
  error?: string;
  conflicts?: number;
}

/** A person's notification preferences (see the server's Settings). */
export interface NotificationSettings {
  pushEnabled: boolean;
  quietStart: string; // "HH:MM" or "" (no quiet hours)
  quietEnd: string;
  tz: string;
  snoozeMinutes: number;
  /** The morning summary of what is due today, sent at digestTime ("HH:MM") in the person's zone. */
  digestEnabled: boolean;
  digestTime: string;
  /** Repeating a reminder that went out while its task is still open (stored inverted so an older app leaves it on). */
  nagOff: boolean;
  /** Minutes between repeats. */
  nagMinutes: number;
}

export interface Person {
  userId: string;
  username: string;
  displayName: string;
}

export interface Member {
  userId: string;
  username: string;
  displayName: string;
  role: string;
}

export interface ListInfo {
  id: string;
  owner: Member;
  role: 'owner' | 'editor' | 'helper' | 'viewer';
  version: number;
  members: Member[];
}

export interface EntityOut {
  type: string;
  id: string;
  listId: string;
  fields: Record<string, FieldState>;
  rev: number;
}

export interface PullResult {
  lists: ListInfo[];
  entities: EntityOut[];
  removed: string[];
}

export interface ConflictItem {
  id: number;
  listId: string;
  entityType: string;
  entityId: string;
  field: string;
  yourValue: string;
  keptValue: string;
  yourStamp: string;
  keptStamp: string;
}

/** What an API key may do: "capture" saves links and tasks, "read" reads, "write" changes (and includes the others). */
export type KeyScope = 'capture' | 'read' | 'write';

/** A personal API key (also the connection code for the browser extension). The secret is only ever shown at creation. */
export interface ApiToken {
  id: number;
  label: string;
  scopes: KeyScope[];
  /** The first characters of the secret, to tell keys apart. */
  prefix: string;
  createdAt: string;
  lastUsedAt: string | null;
  /** Where and with what it was last used, as the proxies in front of the server reported it ('' if never). */
  lastUsedFrom: string;
  lastUsedAgent: string;
  /** The lists the key is limited to; null when it can use every list the person can see. */
  lists: string[] | null;
}

/** One thing that happened to one of the person's keys. */
export interface KeyEvent {
  id: number;
  event: 'created' | 'first_used' | 'renamed' | 'rotated' | 'deleted' | 'revoked_by_admin' | 'password_changed';
  keyId: number;
  keyLabel: string;
  keyPrefix: string;
  scopes: KeyScope[];
  from: string;
  agent: string;
  at: string;
}

/** The server's answer to a spoken (or typed) sentence: see POST /api/capture/say in docs/API.md. */
export interface SayResult {
  message: string; // ready to show a person
  listId: string;
  listName: string;
  tasks: { id: string; title: string }[];
  review: boolean; // the server was unsure and filed a note and a reminder for review
  duplicate: boolean;
  due?: string;
  remindAt?: string;
}

/** Where something shared to ToDone goes: straight to `listId` (with `ask` false), or the person is asked first. */
export interface ShareSettings {
  listId: string; // '' = none chosen
  ask: boolean;
}

export interface Me {
  id: string;
  username: string;
  displayName: string;
  /** In the admin group: the Users page is offered. */
  isAdmin?: boolean;
  /** In the admin group, but signed in too long ago to be trusted with it: the page asks for a new sign-in. */
  adminLapsed?: boolean;
  /** When the person's picture last changed (Unix seconds); absent for none. */
  avatarV?: number;
  /** This server keeps people's passwords itself (it has no identity provider): Settings can change one. */
  local?: boolean;
  /** What files on tasks may be like; absent when this server keeps none (the app then offers no way to attach one). */
  attachments?: AttachmentLimits;
  /** This server is connected to a Mealie, so recipes can be imported; absent when it is not. */
  mealie?: boolean;
}

/** A recipe in Mealie's search. */
export interface MealieRecipe {
  id: string;
  slug: string;
  name: string;
  time?: string;
  /** It has a picture (at mealieImage(id)). */
  image: boolean;
}

/** A recipe with the lines to buy, and the address of its page in Mealie. */
export interface MealieDetail {
  id: string;
  slug: string;
  name: string;
  url: string;
  servings?: number;
  image: boolean;
  ingredients: string[];
}

export interface AttachmentLimits {
  maxBytes: number;
  maxPerTask: number;
}

/** A one-time link an admin hands to a person so they can choose a password. */
export interface AccountLink {
  id: string;
  username: string;
  link: string;
  expiresInDays: number;
}

export interface ApiOptions {
  base?: string;
  headers?: Record<string, string>;
  fetch?: typeof fetch;
  /** This page's build, sent with every request so the server can refuse writes from a page that is not its build. */
  clientBuild?: string;
  /** Told, after every reply, which release and build of the server answered (see lib/buildcheck.ts). */
  onServer?: (info: { build: string | null; version: string | null }) => void;
}

export class Api {
  readonly base: string;
  private readonly headers: Record<string, string>;
  private readonly fetchFn: typeof fetch;
  private readonly onServer?: ApiOptions['onServer'];
  private readonly clientBuild?: string;

  constructor(opts: ApiOptions = {}) {
    this.base = opts.base ?? '';
    this.headers = opts.headers ?? {};
    this.fetchFn = opts.fetch ?? ((...a) => fetch(...a));
    this.onServer = opts.onServer;
    this.clientBuild = opts.clientBuild;
  }

  /** Raw fetch with the same base URL and credentials (used by the live-update stream). */
  async raw(path: string, init: RequestInit = {}): Promise<Response> {
    const res = await this.fetchFn(this.base + path, {
      credentials: 'same-origin',
      ...init,
      headers: { ...(this.clientBuild ? { 'X-ToDone-Client-Build': this.clientBuild } : {}), ...this.headers, ...(init.headers as Record<string, string> | undefined) },
    });
    if (this.onServer) {
      try {
        this.onServer({ build: res.headers.get('X-ToDone-Build'), version: res.headers.get('X-ToDone-Version') });
      } catch {
        /* a reply must never fail because of what is done with its headers */
      }
    }
    return res;
  }

  private async call<T>(method: string, path: string, body?: unknown): Promise<T> {
    let res: Response;
    try {
      res = await this.raw(path, {
        method,
        headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch (e) {
      throw new NetworkError((e as Error).message || 'network error');
    }
    if (res.status === 401) throw new AuthError();
    if (res.status === 204) return undefined as T;
    const text = await res.text().catch(() => '');
    if (!res.ok) {
      let msg = text;
      let said = ''; // what the server itself said, when it said it as {"error": "..."}: safe to show, unlike a proxy's HTML page
      try {
        said = (JSON.parse(text) as { error?: string }).error ?? '';
        msg = said || text;
      } catch {
        /* not JSON */
      }
      const why = said ? `: ${said}` : '';
      // "Too many requests" (and a timeout) mean later, not no: what was sent must be kept and tried again.
      if (res.status === 429 || res.status === 408) throw new NetworkError(`server busy (${res.status})${why}`);
      // A 5xx is the server being unwell, not a refusal: treat it like being offline.
      if (res.status >= 500 || res.status === 502 || res.status === 503 || res.status === 504) throw new NetworkError(`server error ${res.status}${why}`);
      throw new HttpError(res.status, msg);
    }
    try {
      return JSON.parse(text) as T;
    } catch {
      throw new NetworkError('invalid response from server');
    }
  }

  me = () => this.call<Me>('GET', '/api/me');

  /** Send a file's bytes, kept on the server under their SHA-256 (the server checks them against it). */
  putBlob = (listId: string, sha: string, blob: Blob): Promise<void> => this.sendBlob(`/api/lists/${listId}/blobs/${sha}`, blob);
  /** Send the small picture shown for a file in lists. */
  putThumb = (listId: string, sha: string, blob: Blob): Promise<void> => this.sendBlob(`/api/lists/${listId}/blobs/${sha}/thumb`, blob);

  private async sendBlob(path: string, blob: Blob): Promise<void> {
    let res: Response;
    try {
      res = await this.raw(path, { method: 'PUT', headers: { 'Content-Type': 'application/octet-stream' }, body: blob });
    } catch (e) {
      throw new NetworkError((e as Error).message || 'network error');
    }
    if (res.status === 401) throw new AuthError();
    if (res.ok) return;
    const said = ((await res.json().catch(() => ({}))) as { error?: string }).error ?? '';
    const why = said ? `: ${said}` : '';
    if (res.status === 429 || res.status === 408) throw new NetworkError(`server busy (${res.status})${why}`);
    if (res.status >= 500) throw new NetworkError(`server error ${res.status}${why}`);
    throw new HttpError(res.status, said || `could not send the file (${res.status})`);
  }

  /** An attachment's bytes (or its thumbnail), for someone on its list. */
  async attachmentBlob(listId: string, id: string, thumb = false): Promise<Blob> {
    let res: Response;
    try {
      res = await this.raw(`/api/lists/${listId}/attachments/${id}${thumb ? '/thumb' : ''}`);
    } catch (e) {
      throw new NetworkError((e as Error).message || 'network error');
    }
    if (res.status === 401) throw new AuthError();
    if (res.status >= 500 || res.status === 429 || res.status === 408) throw new NetworkError(`server error ${res.status}`);
    if (!res.ok) throw new HttpError(res.status, res.status === 404 ? 'that file is not available' : `could not get the file (${res.status})`);
    return res.blob();
  }
  /** Recipes in Mealie matching some words, best first. The server speaks to Mealie; the access token never reaches this device. */
  async mealieSearch(q: string): Promise<MealieRecipe[]> {
    return (await this.mealieGet<{ recipes: MealieRecipe[] }>(`/api/mealie/recipes?q=${encodeURIComponent(q)}`)).recipes;
  }
  mealieRecipe = (slug: string) => this.mealieGet<MealieDetail>(`/api/mealie/recipes/${encodeURIComponent(slug)}`);
  /** Where a recipe's small picture is (served by this site, as the page may only load images from here). */
  mealieImage = (id: string): string => `${this.base}/api/mealie/images/${encodeURIComponent(id)}`;

  /** A read from Mealie through the server. A failure carries the server's own plain words ("Mealie could not be reached"). */
  private async mealieGet<T>(path: string): Promise<T> {
    let res: Response;
    try {
      res = await this.raw(path);
    } catch (e) {
      throw new NetworkError((e as Error).message || 'network error');
    }
    if (res.status === 401) throw new AuthError();
    if (!res.ok) {
      const said = ((await res.json().catch(() => ({}))) as { error?: string }).error ?? '';
      throw new HttpError(res.status, said || `Mealie did not answer (${res.status})`);
    }
    return (await res.json()) as T;
  }

  /** Keep a JPEG as the person's picture; returns who they now are (with the picture's new version). */
  async setAvatar(jpeg: Blob): Promise<Me> {
    let res: Response;
    try {
      res = await this.raw('/api/me/avatar', { method: 'PUT', headers: { 'Content-Type': 'image/jpeg' }, body: jpeg });
    } catch (e) {
      throw new NetworkError((e as Error).message || 'network error');
    }
    if (res.status === 401) throw new AuthError();
    if (!res.ok) {
      const msg = ((await res.json().catch(() => ({}))) as { error?: string }).error ?? `could not save (${res.status})`;
      if (res.status >= 500) throw new NetworkError(msg);
      throw new HttpError(res.status, msg);
    }
    return (await res.json()) as Me;
  }

  async clearAvatar(): Promise<void> {
    await this.call<void>('DELETE', '/api/me/avatar');
  }

  /** Administrators only: everyone who uses the app, and how. */
  async adminUsers(): Promise<AdminUser[]> {
    return (await this.call<{ users: AdminUser[] }>('GET', '/api/admin/users')).users;
  }
  /** Local sign-in only. Change my own password; every other device of mine is signed out. */
  changePassword = (current: string, next: string) => this.call<void>('POST', '/api/me/password', { current, new: next });
  /** Local sign-in, administrators only: add a person with no password yet, and get the link they choose one at. */
  adminAddPerson = (p: { username: string; displayName: string; isAdmin: boolean }) => this.call<AccountLink>('POST', '/api/admin/people', p);
  /** Local sign-in, administrators only: a fresh link for someone who has lost their password (or never chose one). */
  adminLink = (id: string) => this.call<AccountLink>('POST', `/api/admin/users/${id}/link`);
  /** Local sign-in, administrators only: make someone an admin, or not. */
  adminSetRole = (id: string, isAdmin: boolean) => this.call<void>('PUT', `/api/admin/users/${id}/role`, { isAdmin });
  /** Local sign-in, administrators only: change the name shown for someone (empty goes back to their username). */
  /** Administrators only: sign someone out everywhere and stop them signing in, or let them back. Their data stays. */
  adminRevoke = (id: string) => this.call<void>('POST', `/api/admin/users/${id}/revoke`);
  adminRestore = (id: string) => this.call<void>('POST', `/api/admin/users/${id}/restore`);
  adminSetName = (id: string, displayName: string) => this.call<{ displayName: string }>('PUT', `/api/admin/users/${id}/name`, { displayName });
  async push(changes: Change[]): Promise<ChangeResult[]> {
    return (await this.call<{ results: ChangeResult[] }>('POST', '/api/sync/push', { changes })).results;
  }
  pull = (cursors: Record<string, number>) => this.call<PullResult>('POST', '/api/sync/pull', { cursors });
  /** The server's release number (it can differ from the app's while a new version is still being fetched). */
  async serverVersion(): Promise<string> {
    return (await this.call<{ version: string }>('GET', '/api/version')).version;
  }
  /** The release notes (CHANGELOG.md) as the server has them. */
  async changelog(): Promise<string> {
    return (await this.call<{ markdown: string }>('GET', '/api/changelog')).markdown;
  }
  async members(listId: string): Promise<Member[]> {
    return (await this.call<{ members: Member[] }>('GET', `/api/lists/${listId}/members`)).members;
  }
  share = (listId: string, username: string, role: 'editor' | 'helper' | 'viewer') =>
    this.call<void>('PUT', `/api/lists/${listId}/members/${encodeURIComponent(username)}`, { role });
  /** Tell the server which time zone this device is in (it re-times reminders that follow me). */
  reportZone = (tz: string) => this.call<{ changed: boolean }>('PUT', '/api/settings/zone', { tz });
  /** People to share a list with: matching the text, or (with none) the people you already share with. */
  people = async (q = ''): Promise<Person[]> => (await this.call<{ people: Person[] }>('GET', `/api/people?q=${encodeURIComponent(q)}`)).people;
  shareSettings = () => this.call<ShareSettings>('GET', '/api/settings/share');
  saveShareSettings = (s: ShareSettings) => this.call<ShareSettings>('PUT', '/api/settings/share', s);
  getSettings = () => this.call<NotificationSettings>('GET', '/api/settings');
  saveSettings = (s: NotificationSettings) => this.call<NotificationSettings>('PUT', '/api/settings', s);
  unshare = (listId: string, userId: string) => this.call<void>('DELETE', `/api/lists/${listId}/members/${userId}`);
  async conflicts(): Promise<ConflictItem[]> {
    return (await this.call<{ conflicts: ConflictItem[] }>('GET', '/api/conflicts')).conflicts;
  }
  /** What happened to a task, newest first; `before` is the cursor of the page already had (see lib/history.ts). */
  history = (taskId: string, before = '') => this.call<HistoryPage>('GET', `/api/tasks/${taskId}/history${before ? `?before=${encodeURIComponent(before)}` : ''}`);
  dismissConflict = (id: number) => this.call<void>('POST', `/api/conflicts/${id}/dismiss`);
  logout = () => this.call<void>('POST', '/auth/logout');

  /** Add what a sentence asks for ("add milk, eggs and bread to groceries on friday at 9am"). */
  /** Takes back what a sentence added (it was heard wrong). */
  undoSay = (id: string) => this.call<{ removed: number }>('POST', `/api/capture/say/${id}/undo`);
  say = (body: { text: string; id?: string; defaultList?: string; tz?: string }) => this.call<SayResult>('POST', '/api/capture/say', body);

  // ---- API keys (and the browser extension's connection codes): see /api/v1/keys in docs/API.md ----
  async tokens(): Promise<ApiToken[]> {
    return (await this.call<{ tokens: ApiToken[] }>('GET', '/api/v1/keys')).tokens;
  }
  async keyEvents(): Promise<KeyEvent[]> {
    return (await this.call<{ events?: KeyEvent[] }>('GET', '/api/v1/keys/events')).events ?? [];
  }
  createToken = (label: string, scopes: KeyScope[] = ['capture'], lists?: string[]) =>
    this.call<{ token: string; item: ApiToken }>('POST', '/api/v1/keys', lists ? { label, scopes, lists } : { label, scopes });
  renameToken = (id: number, label: string) => this.call<ApiToken>('PATCH', `/api/v1/keys/${id}`, { label });
  /** A new secret for the same key; the old one stops working at once. */
  rotateToken = (id: number) => this.call<{ token: string; item: ApiToken }>('POST', `/api/v1/keys/${id}/rotate`);
  /** The lists a key could be limited to: the ones the person can see (id and name). */
  async keyLists(): Promise<{ id: string; name: string }[]> {
    return (await this.call<{ lists: { id: string; name: string }[] }>('GET', '/api/v1/lists')).lists;
  }
  deleteToken = (id: number) => this.call<void>('DELETE', `/api/v1/keys/${id}`);

  // ---- web push ----
  pushConfig = () => this.call<{ enabled: boolean; publicKey?: string }>('GET', '/api/push/config');
  pushSubscribe = (sub: { endpoint: string; keys: { p256dh: string; auth: string }; label: string }) => this.call<void>('POST', '/api/push/subscribe', sub);
  pushUnsubscribe = (endpoint: string) => this.call<void>('POST', '/api/push/unsubscribe', { endpoint });
  pushTest = () => this.call<{ devices: number; sent: number; failed: number }>('POST', '/api/push/test', {});
}
