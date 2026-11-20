// Helping people put ToDone on their Home Screen. Android browsers can show a
// real install button; iPhones have no such thing, so they are told the steps.
// The detection and wording live here (pure, and tested); the state is in
// install.svelte.ts.

export type Platform = 'ios' | 'android' | 'other';
export type Browser = 'safari' | 'chrome' | 'firefox' | 'samsung' | 'edge' | 'other';

export function detectPlatform(ua: string, platform = '', touchPoints = 0): Platform {
  // iPadOS 13+ reports itself as a Mac; a Mac with a touch screen is an iPad.
  if (/iPad|iPhone|iPod/.test(ua) || (platform === 'MacIntel' && touchPoints > 1)) return 'ios';
  if (/Android/.test(ua)) return 'android';
  return 'other';
}

export function detectBrowser(ua: string): Browser {
  if (/SamsungBrowser/.test(ua)) return 'samsung';
  if (/EdgA|EdgiOS|Edg\//.test(ua)) return 'edge';
  if (/FxiOS|Firefox/.test(ua)) return 'firefox';
  if (/CriOS|Chrome|Chromium/.test(ua)) return 'chrome';
  if (/Safari/.test(ua)) return 'safari';
  return 'other';
}

/** What to do by hand, for the browsers that cannot show an install button. */
export function manualSteps(platform: Platform, browser: Browser): string[] {
  if (platform === 'ios') {
    if (browser === 'safari') {
      return [
        'Tap the Share button (the square with an arrow pointing up) at the bottom of the screen.',
        'Scroll down and tap “Add to Home Screen”.',
        'Tap “Add”, then open ToDone from your Home Screen.',
      ];
    }
    return [
      'Tap the Share button (the square with an arrow pointing up) next to the address bar.',
      'Tap “Add to Home Screen”. If you do not see it, open this page in Safari and try there.',
      'Tap “Add”, then open ToDone from your Home Screen.',
    ];
  }
  if (platform === 'android') {
    if (browser === 'samsung') {
      return ['Tap the menu button (three lines) at the bottom right.', 'Tap “Add page to”, then “Home screen” (or “Install app” if it is shown).', 'Tap “Add”.'];
    }
    if (browser === 'firefox') return ['Tap the menu button (three dots).', 'Tap “Install”.', 'Tap “Add to Home screen”.'];
    return ['Tap the menu button (three dots) at the top right.', 'Tap “Install app” (or “Add to Home screen”).', 'Tap “Install”.'];
  }
  return ['Look for an install icon at the right of the address bar, or open the browser menu and choose “Install ToDone”.'];
}

/** Why bother: the part that matters most on each platform. */
export function whyInstall(platform: Platform): string {
  return platform === 'ios'
    ? 'On an iPhone, reminders only arrive once ToDone is on your Home Screen.'
    : 'It opens like any other app, works offline, and can send you reminders.';
}

export const DISMISS_MS = 14 * 24 * 3_600_000;

/** True while a "Not now" is still in force (a stored timestamp, in ms). */
export function isDismissed(stored: string | null, nowMs: number): boolean {
  if (!stored) return false;
  const at = Number(stored);
  // A stamp a little ahead of `nowMs` is normal (the page's clock ticks every 30 s);
  // one far ahead is rubbish from storage and must not hide the banner forever.
  return Number.isFinite(at) && at - nowMs < 3_600_000 && nowMs - at < DISMISS_MS;
}

/** Whether to put the install banner on the lists screen. */
export function shouldShowBanner(o: { platform: Platform; standalone: boolean; installed: boolean; dismissedRaw: string | null; nowMs: number }): boolean {
  return o.platform !== 'other' && !o.standalone && !o.installed && !isDismissed(o.dismissedRaw, o.nowMs);
}
