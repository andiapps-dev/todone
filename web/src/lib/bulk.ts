// Turning pasted or typed text into a list of task titles.

/** Most tasks added in one go (a safety net, not something people hit). */
export const MAX_BULK = 200;
const MAX_TITLE = 500;

// "- milk", "* milk", "• milk", "1. milk", "2) milk", "[ ] milk", "[x] milk"
const BULLET = /^\s*(?:[-*•–·]|\d+[.)]|\[[ xX]?\])\s+/;

/**
 * One title per line, with bullets, numbering and checkboxes stripped and blank
 * lines dropped. With `splitCommas`, a line like "milk, eggs, bread" becomes
 * three. Titles are trimmed, single-spaced and cut to the 500-character limit.
 */
export function parseLines(text: string, splitCommas = false): string[] {
  const out: string[] = [];
  for (const line of text.split(/\r?\n/)) {
    const parts = splitCommas ? line.split(',') : [line];
    for (const part of parts) {
      let t = part.replace(BULLET, '').replace(/\s+/g, ' ').trim();
      if (!t) continue;
      if ([...t].length > MAX_TITLE) t = [...t].slice(0, MAX_TITLE).join('');
      out.push(t);
    }
  }
  return out;
}

/** True if the text has at least two non-empty lines: worth offering to add them separately. */
export function looksLikeAList(text: string): boolean {
  return text.split(/\r?\n/).filter((l) => l.trim() !== '').length >= 2;
}
