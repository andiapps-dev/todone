// Whether the person is using the keyboard right now. Moving focus for them (into a page they just opened, back to the
// row after a sheet closes) is a help when they are on the keyboard and a nuisance when they are tapping, so focus is
// only moved after a key press, never after a tap or a click.

let keyboard = false;

/** Start listening. Returns what stops it. */
export function trackInput(target: Window = window): () => void {
  const onKey = (e: KeyboardEvent): void => {
    if (!['Shift', 'Control', 'Alt', 'Meta'].includes(e.key)) keyboard = true;
  };
  const onPointer = (): void => {
    keyboard = false;
  };
  target.addEventListener('keydown', onKey, true);
  target.addEventListener('pointerdown', onPointer, true);
  target.addEventListener('mousedown', onPointer, true);
  target.addEventListener('touchstart', onPointer, true);
  return () => {
    target.removeEventListener('keydown', onKey, true);
    target.removeEventListener('pointerdown', onPointer, true);
    target.removeEventListener('mousedown', onPointer, true);
    target.removeEventListener('touchstart', onPointer, true);
  };
}

export const usingKeyboard = (): boolean => keyboard;
/** For tests. */
export const setUsingKeyboard = (on: boolean): void => {
  keyboard = on;
};
