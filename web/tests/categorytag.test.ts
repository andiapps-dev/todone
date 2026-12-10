import { describe, expect, it } from 'vitest';
import { findTag } from '../src/lib/categorytag';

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
