// Which headed groups are folded away on this device: a way of looking, not a change to anything, so it is remembered
// here and never synced. Everything starts open.

const key = (name: string): string => `todone.folded.${name}`;

export function loadFolded(name: string): boolean {
  try {
    return localStorage.getItem(key(name)) === '1';
  } catch {
    return false; // storage blocked: simply open
  }
}

export function saveFolded(name: string, folded: boolean): void {
  try {
    if (folded) localStorage.setItem(key(name), '1');
    else localStorage.removeItem(key(name));
  } catch {
    /* storage blocked or full: open again next time */
  }
}
