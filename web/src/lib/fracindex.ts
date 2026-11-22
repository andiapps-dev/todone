// Fractional-index keys for manual ordering. Port of internal/fracindex:
// a base-62 fraction 0.d1d2d3...; Between() returns a key strictly between two
// others without touching any neighbour. Keys never end in '0'.

const DIGITS = '0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz';

export class OrderError extends Error {}

const idx = (c: string): number => DIGITS.indexOf(c);

export function valid(k: string): boolean {
  if (k === '' || k[k.length - 1] === '0') return false;
  for (const c of k) if (idx(c) < 0) return false;
  return true;
}

/** a < result < b. Empty a means "before everything", empty b "after everything". */
export function between(a: string, b: string): string {
  if ((a !== '' && !valid(a)) || (b !== '' && !valid(b))) throw new Error('fracindex: malformed key');
  if (b !== '' && a >= b) throw new OrderError('fracindex: a must sort before b');
  return mid(a, b);
}

/**
 * A key strictly before `b`, growing as slowly as it can when it is used again and again on the key it just made (a
 * list that always gets its new tasks at the top). Halving the room, as between('', b) does, adds a character about
 * every 5 additions; stepping down one digit adds one about every 30.
 */
export function before(b: string): string {
  if (!valid(b)) throw new Error('fracindex: malformed key');
  const d = idx(b[0]);
  if (d >= 2) return DIGITS[d - 1];
  if (d === 1) return '0' + DIGITS[Math.floor(DIGITS.length / 2)]; // every key starting with 0 sorts before one starting with 1
  return '0' + before(b.slice(1)); // b is '0' + something, and keys never end in '0', so there is something
}

function mid(a: string, b: string): string {
  if (b !== '') {
    // Skip the shared prefix, treating a as zero-padded.
    let n = 0;
    while (n < b.length) {
      const ca = n < a.length ? a[n] : '0';
      if (ca !== b[n]) break;
      n++;
    }
    if (n > 0) {
      const rest = n < a.length ? a.slice(n) : '';
      return b.slice(0, n) + mid(rest, b.slice(n));
    }
  }
  const da = a === '' ? 0 : idx(a[0]);
  const db = b === '' ? DIGITS.length : idx(b[0]);
  if (db - da > 1) return DIGITS[Math.floor((da + db) / 2)];
  // Consecutive digits.
  if (b.length > 1) return b.slice(0, 1);
  const rest = a.length > 1 ? a.slice(1) : '';
  return DIGITS[da] + mid(rest, '');
}
