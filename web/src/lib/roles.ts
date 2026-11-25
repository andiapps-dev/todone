// What each way of sharing a list allows, in the words shown wherever a role is chosen or explained.
export type SharedRole = 'editor' | 'helper' | 'viewer';

export const ROLE_HELP: Record<SharedRole, string> = {
  editor: 'Can add, change and delete tasks.',
  helper: 'Can tick tasks off, assign them and change dates and notes. Cannot add, delete or rename them.',
  viewer: 'Can look, but not change anything.',
};
