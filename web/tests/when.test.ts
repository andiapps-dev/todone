import { describe, expect, it } from 'vitest';
import { describeWhen, inMinutes, isoToLocalInput, localInputToIso, tomorrowMorning } from '../src/lib/when';

describe('reminder times', () => {
  it('round-trips a local datetime through an ISO instant', () => {
    for (const local of ['2026-12-01T09:00', '2026-07-04T23:59', '2026-03-08T03:30', '2026-11-01T01:30']) {
      const iso = localInputToIso(local)!;
      expect(iso).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/); // what the server accepts
      expect(isoToLocalInput(iso)).toBe(local);
    }
  });

  it('treats empty or garbage as "no reminder"', () => {
    expect(localInputToIso('')).toBeNull();
    expect(localInputToIso('not a date')).toBeNull();
    expect(isoToLocalInput('nonsense')).toBe('');
  });

  it('describes days in words', () => {
    const now = new Date(2026, 11, 1, 12, 0, 0).getTime();
    const at = (d: number, h: number) => new Date(2026, 11, d, h, 0, 0).toISOString();
    expect(describeWhen(at(1, 17), now)).toMatch(/^Today /);
    expect(describeWhen(at(2, 9), now)).toMatch(/^Tomorrow /);
    expect(describeWhen(new Date(2026, 10, 30, 17, 0, 0).toISOString(), now)).toMatch(/^Yesterday /); // Nov 30
    expect(describeWhen(at(10, 9), now)).not.toMatch(/Today|Tomorrow|Yesterday/);
    expect(describeWhen('garbage', now)).toBe('');
  });

  it('computes snooze targets', () => {
    const now = Date.UTC(2026, 11, 1, 12, 0, 0);
    expect(inMinutes(now, 10)).toBe('2026-12-01T12:10:00Z');
    expect(Date.parse(tomorrowMorning(now))).toBeGreaterThan(now);
  });
});
