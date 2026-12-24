// Turning an outline (Markdown checklist or plain text with indentation) into tasks that nest.
//
// Tasks nest up to MAX_TASK_DEPTH levels. An outline can go deeper, so anything below the last level is folded
// into a task at that level whose title carries the path ("At home › Order 3 pies") rather than being dropped.

import { MAX_TASK_DEPTH } from './schema';

/** Most tasks in one import, at every level (a safety net, not something people hit). */
export const MAX_IMPORT = 300;
const MAX_TITLE = 500;
const TAB = 4;

export interface OutlineNode {
  title: string;
  done: boolean;
  children: OutlineNode[];
  /** A link the task carries (a recipe imported from Mealie opens its page in Mealie). */
  url?: string;
}

export interface Outline {
  /** The top-level tasks, each with everything nested under it. */
  tasks: OutlineNode[];
  /** The first line when it was a document title ("# Birthday Party") and so was left out. */
  skippedTitle: string | null;
  /** How many lines were nested deeper than the limit and folded into the title of a task at the last level. */
  folded: number;
  /** How many lines were left out because the import is capped at MAX_IMPORT. */
  dropped: number;
  /** How many titles were cut to the 500-character limit. */
  shortened: number;
  /** Tasks directly in the list. */
  taskCount: number;
  /** Everything nested under them, at every level. */
  subCount: number;
  doneCount: number;
}

const HEADING = /^(#{1,6})\s+(.*)$/;
// "- ", "* ", "+ ", "• ", "– ", "· ", "1. ", "2) ", or a bullet alone on its line
const BULLET = /^(?:[-*+•–·]|\d+[.)])(?:\s+|$)/;
// "[ ] ", "[x] ", "[X] " (after a bullet, or on its own)
const CHECKBOX = /^\[([ xX]?)\]\s+/;

interface Line {
  indent: number;
  text: string;
  done: boolean;
  heading: boolean;
  level: number;
}

function width(leading: string): number {
  let w = 0;
  for (const c of leading) w += c === '\t' ? TAB : 1;
  return w;
}

function clean(s: string): string {
  return s.replace(/\s+/g, ' ').trim();
}

function lines(text: string): Line[] {
  const out: Line[] = [];
  for (const raw of text.split(/\r?\n/)) {
    if (raw.trim() === '') continue;
    const lead = /^[ \t]*/.exec(raw)![0];
    let body = raw.slice(lead.length);
    const h = HEADING.exec(body);
    if (h) {
      const t = clean(h[2].replace(/\s+#+\s*$/, '')); // "## Title ##"
      if (t) out.push({ indent: 0, text: t, done: false, heading: true, level: h[1].length });
      continue;
    }
    let done = false;
    body = body.replace(BULLET, '');
    const c = CHECKBOX.exec(body);
    if (c) {
      done = c[1] !== '' && c[1] !== ' ';
      body = body.slice(c[0].length);
    }
    const t = clean(body);
    if (t) out.push({ indent: width(lead), text: t, done, heading: false, level: 0 });
  }
  return out;
}

/** The depth (0, 1, 2, ...) of each line, from how far it is indented compared with the lines above. */
function depths(ls: Line[]): number[] {
  const stack: number[] = [];
  return ls.map((l) => {
    if (l.heading) return 0; // handled by the caller (headings sit at the top)
    while (stack.length > 0 && stack[stack.length - 1] > l.indent) stack.pop();
    if (stack.length === 0 || stack[stack.length - 1] < l.indent) stack.push(l.indent);
    return stack.length - 1;
  });
}

/**
 * Reads the outline. Rules, in the order a person would expect them:
 *
 * - Bullets (`-`, `*`, `+`, `•`, `1.`, `1)`) are stripped; `[x]` marks an item done, `[ ]` or none does not.
 * - Indentation sets the level (tabs count as four spaces; any consistent amount works).
 * - A Markdown heading becomes a task, and the lines below it nest under it. A single `#` heading on the very
 *   first line, with other headings or no headings after it, is the document's title and is left out.
 * - Tasks nest `levels` levels (MAX_TASK_DEPTH, or fewer when the outline goes under a task); anything deeper becomes a task at the last level titled "parent › child".
 */
export function parseOutline(text: string, levels: number = MAX_TASK_DEPTH): Outline {
  let ls = lines(text);
  let skippedTitle: string | null = null;
  if (ls.length > 1 && ls[0].heading && ls[0].level === 1 && ls.filter((l) => l.heading && l.level === 1).length === 1) {
    skippedTitle = ls[0].text;
    ls = ls.slice(1);
  }
  const hasHeadings = ls.some((l) => l.heading);
  const ds = depths(ls);

  const roots: OutlineNode[] = [];
  let shortened = 0;
  let folded = 0;
  let dropped = 0;
  let count = 0;
  let sectionOpen = false; // a heading has been seen: lines below it nest one level deeper
  // The node at each depth on the way down to the current line (null = it was dropped, and so is what hangs below).
  const stack: (OutlineNode | null)[] = [];
  const titles: string[] = []; // the titles on that way down, for folding

  const cut = (t: string): string => {
    if ([...t].length <= MAX_TITLE) return t;
    shortened++;
    return [...t].slice(0, MAX_TITLE).join('');
  };

  for (let i = 0; i < ls.length; i++) {
    const l = ls[i];
    let d: number; // 0-based depth of this line
    if (l.heading) {
      sectionOpen = true;
      d = 0;
    } else {
      d = Math.min(ds[i] + (hasHeadings && sectionOpen ? 1 : 0), stack.length); // never deeper than what is above it
    }
    stack.length = d;
    titles.length = d;
    titles[d] = l.text;

    // A line below the last level cannot be a child of the last level's task, so it becomes that task's sibling,
    // titled with the path from there ("At home › Pies"): the same place on screen, and nothing is lost.
    const parent = d === 0 ? undefined : stack[Math.min(d, levels - 1) - 1];
    const attachTo = d === 0 ? roots : parent?.children;
    if (attachTo === undefined || count >= MAX_IMPORT) {
      // Nothing to hang it on (its parent was dropped) or the import is full.
      dropped++;
      stack[d] = null;
      continue;
    }
    let title = l.text;
    if (d >= levels) {
      title = titles.slice(levels - 1, d + 1).join(' › ');
      folded++;
    }
    const node: OutlineNode = { title: cut(title), done: l.heading ? false : l.done, children: [] };
    attachTo.push(node);
    count++;
    stack[d] = node;
  }

  let subCount = 0;
  let doneCount = 0;
  const walk = (nodes: OutlineNode[], top: boolean): void => {
    for (const n of nodes) {
      if (!top) subCount++;
      if (n.done) doneCount++;
      walk(n.children, false);
    }
  };
  walk(roots, true);
  return { tasks: roots, skippedTitle, folded, dropped, shortened, taskCount: roots.length, subCount, doneCount };
}
