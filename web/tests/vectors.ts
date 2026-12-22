// The cases the Go implementation writes (go run ./cmd/genvectors > testdata/vectors.json), for conformance.test.ts.
//
// Read when the tests run, not imported: the file is several megabytes, and importing it made the type check work out a
// type for every value in it, which took most of a minute. The shapes below are what the tests use.
import { readFileSync } from 'node:fs';

export interface Vectors {
  meta: { baseMs: number };
  hlc: {
    compare: { a: string; b: string; want: number }[];
    validate: { stamp: string; nowMs: number; skewMs: number; ok: boolean; node?: string; wallMs?: number; counter?: number }[];
    clocks: { node: string; ops: { op: string; phys?: number; stamp?: string; want?: string }[] }[];
  };
  fracindex: {
    between: { a: string; b: string; want?: string; error?: boolean }[];
    valid: { key: string; ok: boolean }[];
  };
  validation: { type: string; field: string; value: unknown; ok: boolean }[];
  dueRepeat: { due: string; repeat: string; every: number; days?: number[] | null; until?: string; today: string; want: string; ok: boolean }[];
  spoken: { now: string; text: string; protect?: string[] | null; want: unknown }[];
  merge: {
    name: string;
    nowMs: number;
    steps: { change: unknown; error: boolean; created: boolean; changed: boolean; row: unknown; conflicts: unknown }[];
  }[];
  reminderIds: { user: string; task: string; id: string }[];
  listPrefIds: { user: string; task: string; id: string }[];
  helper: { allowed: string[]; denied: string[] };
}

export const vectors = JSON.parse(readFileSync(new URL('../testdata/vectors.json', import.meta.url), 'utf8')) as Vectors;
