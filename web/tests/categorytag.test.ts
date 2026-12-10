import { describe, expect, it } from 'vitest';
import { findTag, suggestTags } from '../src/lib/categorytag';

const cats = [
  { id: 'a', name: 'Look at later' },
  { id: 'b', name: 'Produce' },
];

describe('findTag', () => {
  it('takes a trailing #name off and says which category it was', () => {
    expect(findTag('read the plan #look at later', cats)).toEqual({ text: 'read the plan', category: cats[0] });
    expect(findTag('apples #Produce', cats)).toEqual({ text: 'apples', category: cats[1] });
    expect(findTag('apples #lookatlater', cats)?.category.id).toBe('a');
  });
  it('leaves anything that is not exactly a category alone', () => {
    expect(findTag('call #5 about it', cats)).toBeNull();
    expect(findTag('apples #prod', cats)).toBeNull();
    expect(findTag('apples#Produce', cats)).toBeNull();
    expect(findTag('#Produce', cats)).toBeNull(); // nothing left to add
    expect(findTag('apples #Produce', [])).toBeNull();
  });
  it('never guesses between two categories that read the same', () => {
    expect(findTag('x #produce', [...cats, { id: 'c', name: 'PRODUCE' }])).toBeNull();
  });
});

describe('suggestTags', () => {
  it('offers the categories a half-typed #tag could mean', () => {
    expect(suggestTags('buy paint #lo', cats)).toEqual({ from: 10, matches: [cats[0]] });
    expect(suggestTags('x #', cats)?.matches).toEqual(cats);
    expect(suggestTags('#pro', cats)?.from).toBe(0);
  });
  it('offers nothing when there is no # being typed or nothing fits', () => {
    expect(suggestTags('buy paint', cats)).toBeNull();
    expect(suggestTags('call#5', cats)).toBeNull();
    expect(suggestTags('x #zzz', cats)).toBeNull();
    expect(suggestTags('x #lo', [])).toBeNull();
  });
});
