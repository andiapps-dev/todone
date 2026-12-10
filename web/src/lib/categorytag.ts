// "buy paint #look at later": a trailing #name files a new task in that category as it is added.
// Pure, so it can be tested without a screen. Only a tag that names a category of this list exactly (ignoring case,
// spaces and punctuation) counts; anything else stays in the title as typed, so a "#1" or a hashtag is never lost.

export interface TagCategory {
  id: string;
  name: string;
}

export interface Tagged {
  /** What is left of the title once the tag is taken off. */
  text: string;
  category: TagCategory;
}

const squash = (s: string): string => s.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '');

/** The category a trailing "#name" names, and the text without it; null when there is no such tag. */
export function findTag(text: string, categories: TagCategory[]): Tagged | null {
  if (categories.length === 0) return null;
  // Try each "#" from the left: "#look at later" with spaces is a longer name than "#look".
  let from = text.indexOf('#');
  while (from !== -1) {
    const before = text.slice(0, from);
    if (before === '' || /\s$/.test(before)) {
      const name = squash(text.slice(from + 1));
      if (name !== '') {
        const hits = categories.filter((c) => squash(c.name) === name);
        const rest = before.trim();
        if (hits.length === 1 && rest !== '') return { text: rest, category: hits[0] };
      }
    }
    from = text.indexOf('#', from + 1);
  }
  return null;
}

export interface TagSuggestions {
  /** Where the "#" being typed starts, so a pick can replace it. */
  from: number;
  matches: TagCategory[];
}

/** Categories offered while a "#" is being typed at the end of the text ("buy paint #lo"); null when none is. */
export function suggestTags(text: string, categories: TagCategory[], max = 6): TagSuggestions | null {
  const from = text.lastIndexOf('#');
  if (from === -1 || categories.length === 0) return null;
  if (from > 0 && !/\s/.test(text[from - 1])) return null;
  const typed = squash(text.slice(from + 1));
  const matches = categories.filter((c) => squash(c.name).startsWith(typed)).slice(0, max);
  return matches.length > 0 ? { from, matches } : null;
}
