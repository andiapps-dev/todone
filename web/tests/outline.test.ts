import { describe, expect, it } from 'vitest';
import { MAX_IMPORT, parseOutline, type OutlineNode } from '../src/lib/outline';
import { MAX_TASK_DEPTH } from '../src/lib/schema';

const titles = (o: ReturnType<typeof parseOutline>) => o.tasks.map((t) => t.title);
/** A tree as nested [title, children] pairs, for comparing shapes at a glance. */
const shape = (nodes: OutlineNode[]): unknown[] => nodes.map((n) => (n.children.length ? [n.title, shape(n.children)] : n.title));

describe('reading an outline', () => {
  it('makes one task per unindented line and drops blank lines', () => {
    const o = parseOutline('Milk\n\n  \nEggs\r\nBread\n');
    expect(titles(o)).toEqual(['Milk', 'Eggs', 'Bread']);
    expect(o.subCount).toBe(0);
  });

  it('strips every kind of bullet and number, but keeps numbers that are part of the title', () => {
    const o = parseOutline('- a\n* b\n+ c\n• d\n– e\n· f\n1. g\n2) h\n7-Up\n2% milk\n3 apples');
    expect(titles(o)).toEqual(['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', '7-Up', '2% milk', '3 apples']);
  });

  it('reads [x] as done and [ ] or nothing as not done, with or without a bullet', () => {
    const o = parseOutline('- [x] a\n- [X] b\n- [ ] c\n[x] d\n[ ] e\nf');
    expect(o.tasks.map((t) => [t.title, t.done])).toEqual([['a', true], ['b', true], ['c', false], ['d', true], ['e', false], ['f', false]]);
    expect(o.doneCount).toBe(3);
  });

  it('nests an indented line under the line above it, at every level', () => {
    const o = parseOutline('Cleanup\n  Garage\n    Shelves\n      Paint\n  Bedrooms\nSheets');
    expect(shape(o.tasks)).toEqual([['Cleanup', [['Garage', [['Shelves', ['Paint']]]], 'Bedrooms']], 'Sheets']);
    expect([o.taskCount, o.subCount]).toEqual([2, 4]);
  });

  it('accepts any consistent indentation: two spaces, four, or tabs', () => {
    for (const indent of ['  ', '    ', '\t', ' ']) {
      const o = parseOutline(`A\n${indent}a1\n${indent}a2\nB`);
      expect(o.tasks.map((t) => t.children.length), JSON.stringify(indent)).toEqual([2, 0]);
    }
    // A tab and four spaces are the same depth.
    expect(parseOutline('A\n\tb\n    c').tasks[0].children.map((s) => s.title)).toEqual(['b', 'c']);
  });

  it('works with no bullets at all (plain indented text)', () => {
    const o = parseOutline('Party\n  Cake\n  Music\nHome\n  Sheets');
    expect(shape(o.tasks)).toEqual([['Party', ['Cake', 'Music']], ['Home', ['Sheets']]]);
  });

  it('keeps the done state of every level independently', () => {
    const o = parseOutline('- [ ] Move\n  - [x] Boxes\n    - [x] Kitchen\n  - [ ] Truck');
    expect(o.tasks[0].children.map((c) => [c.title, c.done])).toEqual([['Boxes', true], ['Truck', false]]);
    expect(o.tasks[0].children[0].children[0]).toMatchObject({ title: 'Kitchen', done: true });
  });

  it('cleans up spacing and trims', () => {
    expect(titles(parseOutline('   -   lots   of    space   '))).toEqual(['lots of space']);
  });

  it('ignores a bullet with nothing after it', () => {
    expect(titles(parseOutline('- \n-\n* \nreal'))).toEqual(['real']);
  });

  it('a line indented more than it could be (skipping a level) just nests one level', () => {
    const o = parseOutline('A\n        far\nB');
    expect(shape(o.tasks)).toEqual([['A', ['far']], 'B']);
  });
});

describe('the depth limit', () => {
  it('keeps exactly as many levels as tasks can nest', () => {
    const lines = Array.from({ length: MAX_TASK_DEPTH }, (_, i) => `${'  '.repeat(i)}level ${i + 1}`).join('\n');
    const o = parseOutline(lines);
    expect(o.folded).toBe(0);
    let node = o.tasks[0];
    for (let d = 2; d <= MAX_TASK_DEPTH; d++) {
      expect(node.children).toHaveLength(1);
      node = node.children[0];
    }
    expect(node.title).toBe(`level ${MAX_TASK_DEPTH}`);
    expect(node.children).toEqual([]);
  });

  it('folds anything deeper into a sibling at the last level, titled with its path', () => {
    const o = parseOutline(['A', '  B', '    C', '      D', '        E', '          F', '      G'].join('\n'), 4);
    // A > B > C > D is four levels. E and F are too deep: they sit beside D, named from D down.
    const c = o.tasks[0].children[0].children[0];
    expect(c.title).toBe('C');
    expect(c.children.map((x) => x.title)).toEqual(['D', 'D › E', 'D › E › F', 'G']);
    expect(c.children.every((x) => x.children.length === 0)).toBe(true);
    expect(o.folded).toBe(2);
  });

  it('does not carry one branch\'s path into the next', () => {
    const o = parseOutline(['A', '  b', '    c', '      d', '        e', '    c2', '      d2', '        e2'].join('\n'), 4);
    const b = o.tasks[0].children[0];
    expect(b.children.map((x) => x.title)).toEqual(['c', 'c2']);
    expect(b.children[0].children.map((x) => x.title)).toEqual(['d', 'd › e']);
    expect(b.children[1].children.map((x) => x.title)).toEqual(['d2', 'd2 › e2']);
  });

  it('survives a line that dedents to somewhere between two levels', () => {
    const p = parseOutline('A\n    deep\n  middle\nB');
    expect(titles(p)).toEqual(['A', 'B']);
    expect(p.tasks[0].children.map((s) => s.title)).toEqual(['deep', 'middle']);
  });
});

describe('Markdown headings', () => {
  it('treats a heading as a task and nests the lines below it', () => {
    const o = parseOutline('## Before\n- Clean\n- Sheets\n## Day of\n- Cake');
    expect(shape(o.tasks)).toEqual([['Before', ['Clean', 'Sheets']], ['Day of', ['Cake']]]);
  });

  it('keeps indentation under a heading as further nesting', () => {
    const o = parseOutline('## Day of\n- At home\n  - Pies\n    - Apple');
    expect(shape(o.tasks)).toEqual([['Day of', [['At home', [['Pies', ['Apple']]]]]]]);
  });

  it('leaves out a lone # title on the first line', () => {
    const o = parseOutline('# Birthday Party\n- Cake\n- Music');
    expect(o.skippedTitle).toBe('Birthday Party');
    expect(titles(o)).toEqual(['Cake', 'Music']);
  });

  it('leaves out the title when the rest use ## headings', () => {
    const o = parseOutline('# Plan\n## Before\n- a');
    expect(o.skippedTitle).toBe('Plan');
    expect(titles(o)).toEqual(['Before']);
  });

  it('keeps # headings as tasks when there are several (none is a title)', () => {
    const o = parseOutline('# One\n- a\n# Two\n- b');
    expect(o.skippedTitle).toBeNull();
    expect(titles(o)).toEqual(['One', 'Two']);
  });

  it('keeps a lone heading when it is the only line', () => {
    const o = parseOutline('# Just this');
    expect(o.skippedTitle).toBeNull();
    expect(titles(o)).toEqual(['Just this']);
  });

  it('ignores closing hashes and empty headings', () => {
    expect(titles(parseOutline('## Title ##\n##\n- a'))).toEqual(['Title']);
  });

  it('lines before the first heading are ordinary tasks', () => {
    const o = parseOutline('Loose\n## Section\n- item');
    expect(shape(o.tasks)).toEqual(['Loose', ['Section', ['item']]]);
  });
});

describe('limits', () => {
  it('cuts titles to 500 characters and counts them', () => {
    const o = parseOutline('x'.repeat(900) + '\n' + '😀'.repeat(600) + '\nshort');
    expect([...o.tasks[0].title]).toHaveLength(500);
    expect([...o.tasks[1].title]).toHaveLength(500);
    expect(o.shortened).toBe(2);
  });

  it('stops at the cap, says how many were left out', () => {
    const lines = Array.from({ length: MAX_IMPORT + 25 }, (_, i) => `task ${i}`).join('\n');
    const o = parseOutline(lines);
    expect(o.taskCount + o.subCount).toBe(MAX_IMPORT);
    expect(o.dropped).toBe(25);
  });

  it('counts nested tasks toward the cap too, and drops what would hang below a dropped one', () => {
    const lines = ['Parent', ...Array.from({ length: MAX_IMPORT + 5 }, (_, i) => `  child ${i}`)].join('\n');
    const o = parseOutline(lines);
    expect(o.taskCount + o.subCount).toBe(MAX_IMPORT);
    expect(o.dropped).toBe(6);
    const full = parseOutline([...Array.from({ length: MAX_IMPORT }, (_, i) => `t${i}`), 'extra', '  under extra'].join('\n'));
    expect(full.dropped).toBe(2); // "under extra" has nothing to hang from
  });

  it('an empty or blank input has nothing to import', () => {
    for (const t of ['', '   ', '\n\n', '- \n- ']) {
      const o = parseOutline(t);
      expect([o.taskCount, o.subCount, o.dropped]).toEqual([0, 0, 0]);
    }
  });
});

describe('a real checklist: the birthday party plan', () => {
  const doc = `# Birthday Party

- [ ] Open Questions/Decisions

    - [ ] Alex's Clothes

        - [x] Need to determine shirt

        - [ ] Need shoes (white loafers??)

    - [ ] GIft Card box

    - [x] Music

        - [x] from Jordan

- [ ] Party Preparation

    - [x] Week of Party

        - [x] Order cake from Shoprite on 46

    - [ ] Day of Party

        - [ ] At Home

            - [ ] Order 3 pies
`;
  const o = parseOutline(doc);

  it('skips the document title', () => {
    expect(o.skippedTitle).toBe('Birthday Party');
  });
  it('keeps its whole shape, down to four levels', () => {
    expect(shape(o.tasks)).toEqual([
      ['Open Questions/Decisions', [["Alex's Clothes", ['Need to determine shirt', 'Need shoes (white loafers??)']], 'GIft Card box', ['Music', ['from Jordan']]]],
      ['Party Preparation', [['Week of Party', ['Order cake from Shoprite on 46']], ['Day of Party', [['At Home', ['Order 3 pies']]]]]],
    ]);
    expect(o.folded).toBe(0); // nothing had to be folded: this is exactly what four levels are for
  });
  it('keeps the ticks', () => {
    expect(o.doneCount).toBe(5);
    expect(o.tasks[0].children[0].children[0]).toMatchObject({ title: 'Need to determine shirt', done: true });
    expect(o.tasks[1].children[1].children[0].children[0].done).toBe(false);
  });
  it('nothing is lost: every line of the document appears once', () => {
    const lines = doc.split('\n').filter((l) => l.trim() && !l.startsWith('# '));
    expect(o.taskCount + o.subCount).toBe(lines.length);
  });
});
