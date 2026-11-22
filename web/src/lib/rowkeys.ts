// Keys for working through the tasks on screen without a mouse. They act on the row that has the focus, so the
// keyboard and the pointer share one idea of "the current task" (the one you last touched), and screen readers hear
// the same thing sighted keyboard users see. Pure, so every rule is tested without a browser.

export type RowAction =
  | { kind: 'move'; to: 'next' | 'prev' | 'first' | 'last' }
  | { kind: 'into' } // go into the task (its page)
  | { kind: 'up' } // up one level
  | { kind: 'tick' }
  | { kind: 'star' }
  | { kind: 'details' }
  | { kind: 'menu' } // the quick actions: dates, move, duplicate...
  | { kind: 'delete' }
  | { kind: 'reorder'; by: -1 | 1 };

/** What the keys do, for the help screen (`?`). */
export const ROW_SHORTCUTS: { keys: string; what: string }[] = [
  { keys: '↑ ↓  or  j k', what: 'Move between tasks' },
  { keys: '→  or  Enter', what: 'Go into a task' },
  { keys: '←  or  Backspace', what: 'Go up a level' },
  { keys: 'x', what: 'Tick or untick' },
  { keys: 's', what: 'Star' },
  { keys: 'e', what: 'Open its details' },
  { keys: 'm', what: 'Its menu: date, move, duplicate' },
  { keys: 'Delete', what: 'Delete (with Undo)' },
  { keys: 'Shift + ↑ ↓', what: 'Move the task up or down' },
];

interface KeyLike {
  key: string;
  shiftKey?: boolean;
  ctrlKey?: boolean;
  metaKey?: boolean;
  altKey?: boolean;
  target?: EventTarget | null;
}

/** Somewhere text is typed (so letters are letters), unlike a checkbox or a button, which a key can act on. */
export function isTextEntry(target: EventTarget | null | undefined): boolean {
  const el = target as { tagName?: string; type?: string; isContentEditable?: boolean } | null | undefined;
  if (!el || typeof el.tagName !== 'string') return false;
  if (el.isContentEditable) return true;
  if (el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') return true;
  if (el.tagName === 'INPUT') return !['checkbox', 'radio', 'button', 'submit', 'reset'].includes((el.type ?? 'text').toLowerCase());
  return false;
}

/** What a key press means for the focused task row, or null when it means nothing there. */
export function rowKeyAction(e: KeyLike): RowAction | null {
  if (e.ctrlKey || e.metaKey || e.altKey || isTextEntry(e.target)) return null;
  if (e.shiftKey) {
    if (e.key === 'ArrowUp') return { kind: 'reorder', by: -1 };
    if (e.key === 'ArrowDown') return { kind: 'reorder', by: 1 };
    return null; // a capital J or a ? is not a shortcut
  }
  switch (e.key) {
    case 'ArrowDown':
    case 'j':
      return { kind: 'move', to: 'next' };
    case 'ArrowUp':
    case 'k':
      return { kind: 'move', to: 'prev' };
    case 'Home':
      return { kind: 'move', to: 'first' };
    case 'End':
      return { kind: 'move', to: 'last' };
    case 'ArrowRight':
      return { kind: 'into' };
    case 'ArrowLeft':
    case 'Backspace':
      return { kind: 'up' };
    case 'x':
      return { kind: 'tick' };
    case 's':
      return { kind: 'star' };
    case 'e':
      return { kind: 'details' };
    case 'm':
      return { kind: 'menu' };
    case 'Delete':
      return { kind: 'delete' };
  }
  return null;
}
