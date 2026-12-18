/** The release notes (CHANGELOG.md) as a list of releases, for a page people can read. */

export interface Release {
  version: string;
  date: string;
  title: string;
  /** Each note is one bullet, its lines joined. */
  notes: string[];
}

export function parseChangelog(md: string): Release[] {
  const out: Release[] = [];
  let note: string[] | null = null;
  const flush = (): void => {
    const r = out.at(-1);
    if (r && note?.length) r.notes.push(note.join(' '));
    note = null;
  };
  for (const raw of md.split('\n')) {
    const head = /^## \[([^\]]+)\](?:\s+—\s+(\d{4}-\d{2}-\d{2}))?(?:\s+—\s+(.*))?\s*$/.exec(raw);
    if (head) {
      flush();
      out.push({ version: head[1], date: head[2] ?? '', title: (head[3] ?? '').trim(), notes: [] });
    } else if (!out.length) {
      continue; // the introduction before the first release
    } else if (raw.startsWith('- ')) {
      flush();
      note = [raw.slice(2).trim()];
    } else if (note && /^\s+\S/.test(raw)) {
      note.push(raw.trim());
    } else if (!raw.trim()) {
      flush();
    }
  }
  flush();
  return out;
}

export type Piece = { text: string; bold?: boolean; code?: boolean };

/** A note's **bold** and `code`, as pieces to draw (never as HTML). */
export function pieces(text: string): Piece[] {
  const out: Piece[] = [];
  for (const part of text.split(/(\*\*[^*]+\*\*|`[^`]+`)/)) {
    if (!part) continue;
    if (part.startsWith('**') && part.endsWith('**') && part.length > 4) out.push({ text: part.slice(2, -2), bold: true });
    else if (part.startsWith('`') && part.endsWith('`') && part.length > 2) out.push({ text: part.slice(1, -1), code: true });
    else out.push({ text: part });
  }
  return out;
}
