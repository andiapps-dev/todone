// Hybrid logical clock stamps: "<13 hex wall-ms>-<4 hex counter>-<node>".
// Port of internal/hlc. Fixed width, so plain string comparison orders them.

import type { Stamp } from './types';

const STAMP_RE = /^[0-9a-f]{13}-[0-9a-f]{4}-[0-9a-z]{1,32}$/;
const NODE_RE = /^[0-9a-z]{1,32}$/;

export interface ParsedStamp {
  wallMs: number;
  counter: number;
  node: string;
}

export function parse(s: Stamp): ParsedStamp {
  if (typeof s !== 'string' || !STAMP_RE.test(s)) throw new Error(`malformed stamp ${JSON.stringify(s)}`);
  const [wall, counter, ...rest] = s.split('-');
  // The node id cannot contain '-', so rest is exactly one element.
  return { wallMs: parseInt(wall, 16), counter: parseInt(counter, 16), node: rest.join('-') };
}

export function node(s: Stamp): string {
  try {
    return parse(s).node;
  } catch {
    return '';
  }
}

/** -1, 0 or 1. Plain code-unit comparison is correct because stamps are fixed-width ASCII. */
export function compare(a: Stamp, b: Stamp): -1 | 0 | 1 {
  return a < b ? -1 : a > b ? 1 : 0;
}

/** Rejects malformed stamps and stamps further in the future than maxSkewMs. */
export function validate(s: Stamp, nowMs: number, maxSkewMs: number): void {
  const { wallMs } = parse(s);
  if (wallMs > nowMs + maxSkewMs) throw new Error('stamp is too far in the future');
}

export function format(wallMs: number, counter: number, nodeId: string): Stamp {
  return `${wallMs.toString(16).padStart(13, '0')}-${counter.toString(16).padStart(4, '0')}-${nodeId}`;
}

/** Generates monotonically increasing stamps for one device. */
export class Clock {
  private wall = 0;
  private counter = 0;

  constructor(
    readonly node: string,
    private readonly nowMs: () => number = () => Date.now(),
  ) {
    if (!NODE_RE.test(node)) throw new Error(`invalid node id ${JSON.stringify(node)}`);
  }

  /** A stamp strictly greater than any this clock has produced or observed. */
  now(): Stamp {
    const phys = this.nowMs();
    if (phys > this.wall) {
      this.wall = phys;
      this.counter = 0;
    } else {
      this.counter++;
    }
    if (this.counter > 0xffff) {
      // Keep the fixed width: borrow a millisecond.
      this.wall++;
      this.counter = 0;
    }
    return format(this.wall, this.counter, this.node);
  }

  /** Advance past a stamp seen from another device, so our next write sorts after it. */
  observe(s: Stamp): void {
    let p: ParsedStamp;
    try {
      p = parse(s);
    } catch {
      return;
    }
    if (p.wallMs > this.wall || (p.wallMs === this.wall && p.counter > this.counter)) {
      this.wall = p.wallMs;
      this.counter = p.counter;
    }
  }

  /** Restore state after a restart (the highest stamp ever issued or observed). */
  restore(s: Stamp): void {
    this.observe(s);
  }

  get high(): Stamp {
    return this.wall === 0 ? '' : format(this.wall, this.counter, this.node);
  }
}
