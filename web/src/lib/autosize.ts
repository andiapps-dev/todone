// A one-line value that may be long (a task's name): a box that grows to show all of it. CSS alone cannot do this in
// every browser yet.
export function autosize(el: HTMLTextAreaElement, _value?: string): { update: () => void; destroy: () => void } {
  const fit = (): void => {
    el.style.height = 'auto';
    // The height set includes any border, which scrollHeight leaves out. (0 where nothing is laid out, as in tests.)
    if (el.scrollHeight > 0) el.style.height = `${el.scrollHeight + el.offsetHeight - el.clientHeight}px`;
  };
  const later = (): void => void requestAnimationFrame(fit); // once the new value is on screen
  el.addEventListener('input', fit);
  window.addEventListener('resize', fit);
  later();
  return {
    update: later,
    destroy: () => {
      el.removeEventListener('input', fit);
      window.removeEventListener('resize', fit);
    },
  };
}
