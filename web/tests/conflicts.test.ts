import { describe, expect, it } from 'vitest';
import { describeField, describeValue } from '../src/lib/conflicts';

describe('review screen wording', () => {
  it('shows values in plain words, never raw JSON', () => {
    expect(describeValue('title', '"Tacos"')).toBe('Tacos');
    expect(describeValue('title', '""')).toBe('empty');
    expect(describeValue('completed', 'true')).toBe('done');
    expect(describeValue('completed', 'false')).toBe('not done');
    expect(describeValue('deleted', 'true')).toBe('deleted');
    expect(describeValue('due_date', 'null')).toBe('none');
    expect(describeValue('due_date', '"2026-12-01"')).toBe('2026-12-01');
    expect(describeValue('title', 'not json')).toBe('not json');
  });

  it('names fields the way a person would', () => {
    expect(describeField('due_date')).toBe('due date');
    expect(describeField('completed')).toBe('done status');
    expect(describeField('description')).toBe('notes');
    expect(describeField('mystery')).toBe('mystery');
  });
});
