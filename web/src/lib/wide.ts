/** Whether the screen is wide enough for details to sit beside the page (the same width Sheet.svelte docks at). */
export const WIDE_QUERY = '(min-width: 960px)';
export function isWide(): boolean {
  return typeof matchMedia === 'function' && matchMedia(WIDE_QUERY).matches;
}
