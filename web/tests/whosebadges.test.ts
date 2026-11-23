import { describe, expect, it } from 'vitest';
import { badgesFor } from '../src/lib/whose';

const person = (id: string, name: string) => ({ id, name, count: 1 });

describe('initials for many people', () => {
  it('names are used below three other people', () => {
    expect(badgesFor([person('a', 'Kim'), person('b', 'Olga')])).toBeNull();
  });

  it('give each person on a page a different colour, even when their ids would pick the same one', () => {
    const people = ['k', 'o', 'n', 'v', 'x', 'y', 'z', 'w'].map((id, i) => person(`id-${id}-${i}`, `P${i}`));
    const colors = [...badgesFor(people)!.values()].map((b) => b.color);
    expect(new Set(colors).size).toBe(colors.length);
  });

  it('two people who share an initial get two letters', () => {
    const b = badgesFor([person('1', 'Kim'), person('2', 'Kelly'), person('3', 'Olga')])!;
    expect(b.get('1')!.short).toBe('Ki');
    expect(b.get('2')!.short).toBe('Ke');
    expect(b.get('3')!.short).toBe('O');
  });
});
