// The merge rule: every field of every entity is an independent last-writer-wins
// register ordered by hybrid-logical-clock stamp. Port of internal/merge/merge.go
// and held to it by the Go-generated vectors in testdata/vectors.json.
//
// Because the rule is identical on the server and on every device, all replicas
// converge to the same state whatever order changes arrive in, however many times.

import * as hlc from './hlc';
import { SCHEMAS, validId } from './schema';
import type { Change, Conflict, FieldState, Row } from './types';

/** How far in the future an incoming stamp may be. */
export const MAX_CLOCK_SKEW_MS = 24 * 3600 * 1000;

export interface MergeResult {
  row: Row;
  created: boolean;
  /** Any field's value or stamp advanced: persist, and (server) bump the list version. */
  changed: boolean;
  conflicts: Conflict[];
}

export class ChangeError extends Error {}

/** Value equality for JSON values (the synced values are primitives and null). */
export function sameValue(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

const sortedFields = (m: Record<string, FieldState>): string[] => Object.keys(m).sort();

/** Throws a ChangeError if the change breaks the schema. Mirrors Go's Validate. */
export function validate(c: Change, existing: Row | null, nowMs: number): void {
  const spec = SCHEMAS[c.type];
  if (!spec) throw new ChangeError(`unknown entity type ${JSON.stringify(c.type)}`);
  if (!validId(c.id)) throw new ChangeError(`invalid id ${JSON.stringify(c.id)}`);
  const names = sortedFields(c.fields ?? {});
  if (names.length === 0) throw new ChangeError('change has no fields');
  for (const name of names) {
    const f = c.fields[name];
    const fs = spec[name];
    if (!fs) throw new ChangeError(`unknown field ${JSON.stringify(name)}`);
    try {
      hlc.validate(f.stamp, nowMs, MAX_CLOCK_SKEW_MS);
    } catch (e) {
      throw new ChangeError(`field ${JSON.stringify(name)}: ${(e as Error).message}`);
    }
    if (f.value === undefined) throw new ChangeError(`field ${JSON.stringify(name)}: missing value`);
    if (f.base) {
      try {
        hlc.parse(f.base);
      } catch (e) {
        throw new ChangeError(`field ${JSON.stringify(name)}: bad base: ${(e as Error).message}`);
      }
    }
    const msg = fs.validate?.(f.value) ?? null;
    if (msg) throw new ChangeError(`field ${JSON.stringify(name)}: ${msg}`);
    if (existing && fs.immutable) {
      const cur = existing.fields[name];
      if (cur && !sameValue(cur.value, f.value)) {
        throw new ChangeError(`field ${JSON.stringify(name)} cannot be changed after creation`);
      }
    }
  }
  if (!existing) {
    for (const [name, fs] of Object.entries(spec)) {
      if (fs.required && !(name in c.fields)) throw new ChangeError(`missing required field ${JSON.stringify(name)}`);
    }
  }
}

/**
 * Merge a change into an existing row (null if new). Never mutates `existing`.
 * Throws a ChangeError if the whole change is rejected; nothing applies then.
 */
export function apply(existing: Row | null, c: Change, nowMs: number): MergeResult {
  validate(c, existing, nowMs);
  const row: Row = { type: c.type, id: c.id, fields: {} };
  const res: MergeResult = { row, created: false, changed: false, conflicts: [] };
  if (!existing) {
    res.created = res.changed = true;
  } else {
    for (const [k, v] of Object.entries(existing.fields)) row.fields[k] = { ...v };
  }

  for (const name of sortedFields(c.fields)) {
    const { base, ...incoming } = c.fields[name];
    const inState: FieldState = { ...incoming }; // base is never stored
    const cur = row.fields[name];
    if (!cur) {
      row.fields[name] = inState;
      res.changed = true;
      continue;
    }
    const cmp = hlc.compare(inState.stamp, cur.stamp);
    if (cmp > 0) {
      // The incoming write wins. If its author had not seen the value it
      // replaces (an empty base means "saw nothing"), and a different device
      // wrote it with a different value, that replaced value is a conflict
      // loser rather than silently lost.
      if (
        hlc.compare(cur.stamp, base ?? '') > 0 &&
        hlc.node(cur.stamp) !== hlc.node(inState.stamp) &&
        !sameValue(inState.value, cur.value)
      ) {
        res.conflicts.push({ field: name, loser: cur, winner: inState });
      }
      row.fields[name] = inState;
      res.changed = true;
    } else if (cmp === 0) {
      // Already applied: retries are no-ops.
    } else if (!sameValue(inState.value, cur.value) && hlc.node(inState.stamp) !== hlc.node(cur.stamp)) {
      // Lost. Only a conflict if it is a different value from a different
      // device; a device's own older edit arriving late is just history.
      res.conflicts.push({ field: name, loser: inState, winner: cur });
    }
  }
  return res;
}
