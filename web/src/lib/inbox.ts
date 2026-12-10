// The Inbox is a list like any other, but it is shown with Today, Upcoming and Important (on the home page and in the
// sidebar) instead of among the lists, because it is where things land first. This finds it.

import type { Engine } from './engine';

/**
 * The person's Inbox: a list they own named "Inbox" (any case), preferring one they share with nobody (what is sent
 * there by default is private to them). null when they have none yet; it is made the first time something needs it.
 */
export function inboxId(e: Engine): string | null {
  const mine = e.listIds().filter((id) => e.role(id) === 'owner' && e.listName(id).trim().toLowerCase() === 'inbox');
  return mine.find((id) => (e.listInfo(id)?.members.length ?? 0) === 0) ?? mine[0] ?? null;
}
