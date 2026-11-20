import { describe, expect, it } from 'vitest';
import { reminderPresets } from '../src/lib/when';

const now = Date.parse('2026-12-01T12:00:00Z');

describe('reminder presets', () => {
  it('offers moments from now', () => {
    const p = reminderPresets(now, null);
    expect(p.map((x) => x.label)).toEqual(['In 5 minutes', 'In 30 minutes', 'In 1 hour', 'In 1 day', 'In 1 week']);
    expect(p[0].iso).toBe('2026-12-01T12:05:00Z');
    expect(p[3].iso).toBe('2026-12-02T12:00:00Z');
  });

  it('adds the morning of the due date and the morning before, when they are still ahead', () => {
    const p = reminderPresets(now, '2026-12-25');
    expect(p.map((x) => x.id)).toContain('due');
    expect(p.map((x) => x.id)).toContain('due-1');
    const d = new Date(p.find((x) => x.id === 'due')!.iso);
    expect([d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes()]).toEqual([2026, 11, 25, 9, 0]); // 9:00 local
  });

  it('leaves out choices that are already in the past', () => {
    expect(reminderPresets(now, '2020-01-01').map((x) => x.id)).not.toContain('due');
    expect(reminderPresets(now, 'garbage').map((x) => x.id)).not.toContain('due');
  });
});
