// Keyboard shortcuts for the desktop: single keys that never fire while someone is typing, and two-key "go to" jumps
// (press g, then a letter). Pure, so every rule is unit tested without a browser.

export type ShortcutAction =
  | { kind: 'add' } // put the cursor in the add box (or open quick add)
  | { kind: 'search' }
  | { kind: 'help' }
  | { kind: 'go'; hash: string };

export const SHORTCUTS: { keys: string; what: string }[] = [
  { keys: 'q', what: 'Add a task' },
  { keys: '/', what: 'Search' },
  { keys: 'g then t', what: 'Go to Today' },
  { keys: 'g then u', what: 'Go to Upcoming' },
  { keys: 'g then i', what: 'Go to Important' },
  { keys: 'g then h', what: 'Go to all lists' },
  { keys: '?', what: 'Show these shortcuts' },
  { keys: 'Esc', what: 'Close what is open, or go up a level' },
];

const GO: Record<string, string> = { t: '#/today', u: '#/upcoming', i: '#/important', h: '#/' };
/** How long after g the second key still counts. */
export const GO_WINDOW_MS = 1500;

interface KeyLike {
  key: string;
  ctrlKey?: boolean;
  metaKey?: boolean;
  altKey?: boolean;
  target?: EventTarget | null;
}

/** True when the key was pressed inside something the person types into (or a menu, or a dialog). */
export function isTyping(target: EventTarget | null | undefined): boolean {
  const el = target as { tagName?: string; isContentEditable?: boolean; closest?: (s: string) => unknown } | null | undefined;
  if (!el || typeof el.tagName !== 'string') return false;
  if (el.isContentEditable) return true;
  if (['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName)) return true;
  return !!el.closest?.('[role="dialog"], [role="menu"]');
}

export class Shortcuts {
  private pendingG: number | null = null;

  /** Feed a key press; returns what to do, or null if it is not a shortcut. `now` is in milliseconds. */
  press(e: KeyLike, now: number): ShortcutAction | null {
    if (e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) {
      this.pendingG = null;
      return null;
    }
    const k = e.key;
    if (this.pendingG !== null && now - this.pendingG <= GO_WINDOW_MS) {
      this.pendingG = null;
      const hash = GO[k.toLowerCase()];
      return hash ? { kind: 'go', hash } : null;
    }
    this.pendingG = null;
    switch (k) {
      case 'q':
        return { kind: 'add' };
      case '/':
        return { kind: 'search' };
      case '?':
        return { kind: 'help' };
      case 'g':
        this.pendingG = now;
        return null;
    }
    return null;
  }
}
