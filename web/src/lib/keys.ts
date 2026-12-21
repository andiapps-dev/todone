// What an API key may do, in words (see lib/api.ts KeyScope).
import type { KeyScope } from './api';

/** The most keys a person can have; the server enforces it, this is for the words on the page. */
export const KEY_LIMIT = 10;

export const ACCESS: { id: string; label: string; scopes: KeyScope[] }[] = [
  { id: 'capture', label: 'Save links and tasks (extension, voice app)', scopes: ['capture'] },
  { id: 'read', label: 'Read only: view lists and tasks', scopes: ['read'] },
  { id: 'write', label: 'Read and write: view, create, edit and complete', scopes: ['write'] },
];

/** What a key holding these scopes can do, as a short label: "Read and write", "Read only", "Save links and tasks". */
export function accessText(scopes: KeyScope[] | undefined): string {
  const s = scopes ?? ['capture'];
  if (s.includes('write')) return 'Read and write';
  if (s.includes('read')) return s.includes('capture') ? 'Read only, and save links and tasks' : 'Read only';
  return 'Save links and tasks';
}

/** One line of a key's history: what happened, to which key. */
export function eventText(e: { event: string; keyLabel: string; scopes: KeyScope[] }): string {
  const who = `“${e.keyLabel}” (${accessText(e.scopes)})`;
  switch (e.event) {
    case 'created':
      return `Created ${who}`;
    case 'first_used':
      return `First used ${who}`;
    case 'renamed':
      return `Renamed ${who}`;
    case 'rotated':
      return `Replaced the secret of ${who}`;
    case 'deleted':
      return `Revoked ${who}`;
    case 'revoked_by_admin':
      return `Ended by an administrator: ${who}`;
    case 'password_changed':
      return `Ended when the password was changed: ${who}`;
    default:
      return `${e.event} ${who}`;
  }
}

/** Where something came from, in a few words: the address, then the program that made the request (a browser's long
 * description is cut short). */
export function fromText(from: string, agent: string): string {
  const short = agent.length > 40 ? `${agent.slice(0, 40).trimEnd()}…` : agent;
  const parts = [from && `from ${from}`, short].filter(Boolean);
  return parts.join(' · ');
}

/** The lists a key is limited to, in words: "All lists", or their names (a list that is gone is not named). */
export function listsText(ids: string[] | null | undefined, names: Record<string, string>): string {
  if (!ids) return 'All lists';
  const known = ids.map((id) => names[id]).filter(Boolean);
  const gone = ids.length - known.length;
  return [...known, ...(gone > 0 ? [`${gone} removed`] : [])].join(', ') || 'No lists';
}
