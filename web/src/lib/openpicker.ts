/** Open a date field's own picker when its chip or menu row is tapped. */
export function openPicker(ev: Event): void {
  try {
    (ev.currentTarget as HTMLInputElement).showPicker?.();
  } catch {
    /* not allowed here (no user gesture, or an old browser): the field still works by typing */
  }
}
