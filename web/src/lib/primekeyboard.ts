// An iPhone only brings up the keyboard for a focus made during the tap itself. What is to be typed into (a task's name
// in its details) is not on the page until a moment later, so during the tap an unseen box takes the focus and holds
// the keyboard up; when the real box takes the focus from it, the keyboard stays.

let holder: HTMLInputElement | null = null;

export function primeKeyboard(): void {
  // Only for touch: with a mouse there is no on-screen keyboard, and focusing later works as it is.
  if (typeof matchMedia !== 'function' || !matchMedia('(pointer: coarse)').matches) return;
  releaseKeyboard();
  const box = document.createElement('input');
  box.setAttribute('aria-hidden', 'true');
  box.tabIndex = -1;
  box.className = 'keyboard-holder';
  document.body.appendChild(box);
  box.focus({ preventScroll: true });
  holder = box;
  setTimeout(() => holder === box && releaseKeyboard(), 1500); // nothing came to take over
}

export function releaseKeyboard(): void {
  holder?.remove();
  holder = null;
}
