// Plain-words descriptions for the review screen. The server stores the two
// competing values as JSON text; people should never see that.

export const FIELD_LABEL: Record<string, string> = {
  title: 'title',
  name: 'name',
  description: 'notes',
  completed: 'done status',
  due_date: 'due date',
  deleted: 'deletion',
};

/** "Milk" -> Milk; true on `completed` -> done; null on `due_date` -> none. */
export function describeValue(field: string, json: string): string {
  let v: unknown;
  try {
    v = JSON.parse(json);
  } catch {
    return json;
  }
  if (v === null || v === undefined) return 'none';
  if (typeof v === 'boolean') {
    if (field === 'completed') return v ? 'done' : 'not done';
    if (field === 'deleted') return v ? 'deleted' : 'not deleted';
    return v ? 'yes' : 'no';
  }
  if (typeof v === 'string') return v === '' ? 'empty' : v;
  return String(v);
}

export function describeField(field: string): string {
  return FIELD_LABEL[field] ?? field;
}
