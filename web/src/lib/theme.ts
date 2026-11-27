// Light / Dark / Auto (follow the phone). The choice is remembered on this
// device and applied as a data-theme attribute that the stylesheet reads.

export type Theme = 'auto' | 'light' | 'dark';

const KEY = 'todone.theme';

/** Anything that is not a known choice means Auto. */
export function normalizeTheme(v: unknown): Theme {
  return v === 'light' || v === 'dark' ? v : 'auto';
}

export function getTheme(): Theme {
  try {
    return normalizeTheme(localStorage.getItem(KEY));
  } catch {
    return 'auto'; // storage can be blocked (private windows)
  }
}

/** On the dev instance the phone's status bar is red too, where the phone takes any notice. */
const DEV_CHROME = '#dc2626';

/** Colour of the phone's status bar / browser chrome for each look. */
const CHROME: Record<'light' | 'dark', string> = { light: '#f5f6f8', dark: '#0c1018' };

export function applyTheme(t: Theme): void {
  const root = document.documentElement;
  if (t === 'auto') root.removeAttribute('data-theme');
  else root.setAttribute('data-theme', t);
  const dark = t === 'dark' || (t === 'auto' && window.matchMedia?.('(prefers-color-scheme: dark)').matches);
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', root.dataset?.env === 'dev' ? DEV_CHROME : CHROME[dark ? 'dark' : 'light']);
}

export function setTheme(t: Theme): void {
  try {
    if (t === 'auto') localStorage.removeItem(KEY);
    else localStorage.setItem(KEY, t);
  } catch {
    /* still applies for this visit */
  }
  applyTheme(t);
}
