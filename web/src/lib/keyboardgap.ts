// How far to lift the bars at the bottom of the screen so the on-screen keyboard does not cover them.
//
// The numbers a browser gives for this cannot be taken on trust: an iPhone can go on reporting a keyboard after it has
// closed, or nonsense just after the app is woken, and a lift that is too big puts the add bar off the top of the
// screen until the app is restarted. So there is a lift only while something is being typed into, and never more than
// a keyboard could really take.

/** No keyboard covers more of the screen than this. */
const MOST = 0.65;

export function keyboardGap(innerHeight: number, viewportHeight: number, offsetTop: number, typing: boolean): number {
  if (!typing || !(viewportHeight > 0) || !(innerHeight > 0)) return 0;
  const gap = Math.round(innerHeight - viewportHeight - offsetTop);
  return gap > 0 && gap <= innerHeight * MOST ? gap : 0;
}

/** Whether the focus is somewhere that brings up a keyboard. */
export function takesTyping(el: Element | null): boolean {
  if (!el) return false;
  if ((el as HTMLElement).isContentEditable || el.tagName === 'TEXTAREA') return true;
  return el.tagName === 'INPUT' && !['button', 'checkbox', 'radio', 'submit', 'reset', 'file', 'range', 'color'].includes((el as HTMLInputElement).type);
}

/** Keep `--kb` on the page up to date; returns how to stop. */
export function followKeyboard(): () => void {
  const vv = window.visualViewport;
  if (!vv) return () => {};
  const update = (): void => {
    const gap = keyboardGap(window.innerHeight, vv.height, vv.offsetTop, takesTyping(document.activeElement));
    document.documentElement.style.setProperty('--kb', `${gap}px`);
  };
  // After the focus leaves, a little later: a tap on a button in the bar must land before the bar moves.
  let timer: ReturnType<typeof setTimeout> | undefined;
  const soon = (): void => {
    clearTimeout(timer);
    timer = setTimeout(update, 300);
  };
  vv.addEventListener('resize', update);
  vv.addEventListener('scroll', update);
  document.addEventListener('focusin', update);
  document.addEventListener('focusout', soon);
  document.addEventListener('visibilitychange', soon);
  window.addEventListener('pageshow', soon);
  update();
  return () => {
    clearTimeout(timer);
    vv.removeEventListener('resize', update);
    vv.removeEventListener('scroll', update);
    document.removeEventListener('focusin', update);
    document.removeEventListener('focusout', soon);
    document.removeEventListener('visibilitychange', soon);
    window.removeEventListener('pageshow', soon);
    document.documentElement.style.removeProperty('--kb');
  };
}
