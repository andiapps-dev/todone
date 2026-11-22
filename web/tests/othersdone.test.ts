// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { describeAssignedToMe, describeOthersDone, setShowOthersDone, showOthersDone } from '../src/lib/othersdone';

const names: Record<string, string> = { k: 'Kim', s: 'Sam', l: 'Lee', o: 'Olga' };
const nameOf = (u: string) => names[u] ?? 'Someone';
const lists: Record<string, string> = { g: 'Groceries', c: 'Chores', n: '' };
const listNameOf = (l: string) => lists[l] ?? '';
const ev = (by: string, listId = 'g', title = 'Milk') => ({ taskId: `${by}${listId}${title}`, listId, title, by });

afterEach(() => localStorage.clear());

describe('what you are told when someone finishes a task', () => {
  it('names the person, the task and the list', () => {
    expect(describeOthersDone([ev('k')], nameOf, listNameOf)).toBe('Kim finished “Milk” in Groceries');
  });

  it('turns several from one person into one message', () => {
    expect(describeOthersDone([ev('k'), ev('k', 'g', 'Eggs'), ev('k', 'g', 'Bread')], nameOf, listNameOf)).toBe('Kim finished 3 tasks in Groceries');
  });

  it('leaves the list out when they were in several, or it has no name', () => {
    expect(describeOthersDone([ev('k', 'g'), ev('k', 'c')], nameOf, listNameOf)).toBe('Kim finished 2 tasks');
    expect(describeOthersDone([ev('k', 'n')], nameOf, listNameOf)).toBe('Kim finished “Milk”');
  });

  it('names two people, then counts the rest', () => {
    expect(describeOthersDone([ev('k'), ev('s')], nameOf, listNameOf)).toBe('Kim and Sam finished 2 tasks in Groceries');
    expect(describeOthersDone([ev('k'), ev('s'), ev('l'), ev('o')], nameOf, listNameOf)).toBe('Kim and 3 others finished 4 tasks in Groceries');
  });

  it('shortens a very long title', () => {
    const long = 'x'.repeat(80);
    const text = describeOthersDone([ev('k', 'g', long)], nameOf, listNameOf);
    expect(text).toContain('…');
    expect(text.length).toBeLessThan(80);
  });
});

describe('the switch on this device', () => {
  it('is on until it is turned off, and can be turned on again', () => {
    expect(showOthersDone()).toBe(true);
    setShowOthersDone(false);
    expect(showOthersDone()).toBe(false);
    setShowOthersDone(true);
    expect(showOthersDone()).toBe(true);
  });
});

describe('what you are told when someone gives you a task', () => {
  it('says who, what and where, for one task, many, and several people', () => {
    expect(describeAssignedToMe([ev('k')], nameOf, listNameOf)).toBe('Kim gave you “Milk” in Groceries');
    expect(describeAssignedToMe([ev('k'), ev('k', 'g', 'Eggs'), ev('k', 'g', 'Bread')], nameOf, listNameOf)).toBe('Kim gave you 3 tasks in Groceries');
    expect(describeAssignedToMe([ev('k', 'g'), ev('k', 'c')], nameOf, listNameOf)).toBe('Kim gave you 2 tasks');
    expect(describeAssignedToMe([ev('k'), ev('s')], nameOf, listNameOf)).toBe('Kim and Sam gave you 2 tasks in Groceries');
    expect(describeAssignedToMe([ev('k'), ev('s'), ev('l')], nameOf, listNameOf)).toBe('Kim and 2 others gave you 3 tasks in Groceries');
    expect(describeAssignedToMe([ev('k', 'g', 'x'.repeat(80))], nameOf, listNameOf)).toContain('…');
  });
});
