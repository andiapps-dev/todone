import { describe, expect, it } from 'vitest';
import { DISMISS_MS, detectBrowser, detectPlatform, isDismissed, manualSteps, shouldShowBanner, whyInstall } from '../src/lib/install';

const UA = {
  iphoneSafari: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1',
  iphoneChrome: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/126.0.6478.153 Mobile/15E148 Safari/604.1',
  ipadDesktopClass: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15',
  androidChrome: 'Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36',
  samsung: 'Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/25.0 Chrome/121.0.0.0 Mobile Safari/537.36',
  androidFirefox: 'Mozilla/5.0 (Android 14; Mobile; rv:127.0) Gecko/127.0 Firefox/127.0',
  windowsChrome: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36',
  macSafari: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15',
};

describe('what kind of device this is', () => {
  it('recognises iPhones, iPads (even posing as a Mac) and Android', () => {
    expect(detectPlatform(UA.iphoneSafari)).toBe('ios');
    expect(detectPlatform(UA.iphoneChrome)).toBe('ios');
    expect(detectPlatform(UA.ipadDesktopClass, 'MacIntel', 5)).toBe('ios'); // an iPad
    expect(detectPlatform(UA.macSafari, 'MacIntel', 0)).toBe('other'); // a real Mac
    expect(detectPlatform(UA.androidChrome)).toBe('android');
    expect(detectPlatform(UA.windowsChrome)).toBe('other');
  });
  it('recognises the browser', () => {
    expect(detectBrowser(UA.iphoneSafari)).toBe('safari');
    expect(detectBrowser(UA.iphoneChrome)).toBe('chrome');
    expect(detectBrowser(UA.androidChrome)).toBe('chrome');
    expect(detectBrowser(UA.samsung)).toBe('samsung'); // before Chrome: it contains "Chrome" too
    expect(detectBrowser(UA.androidFirefox)).toBe('firefox');
    expect(detectBrowser('Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 Chrome/120 Mobile Safari/537.36 EdgA/120')).toBe('edge');
  });
});

describe('what to tell people', () => {
  it('gives iPhone steps, with a Safari hint for other iOS browsers', () => {
    const safari = manualSteps('ios', 'safari').join(' ');
    expect(safari).toContain('Share button');
    expect(safari).toContain('Add to Home Screen');
    expect(safari).not.toContain('open this page in Safari');
    expect(manualSteps('ios', 'chrome').join(' ')).toContain('open this page in Safari');
  });
  it('gives Android steps that differ by browser', () => {
    expect(manualSteps('android', 'chrome').join(' ')).toContain('Install app');
    expect(manualSteps('android', 'samsung').join(' ')).toContain('Add page to');
    expect(manualSteps('android', 'firefox').join(' ')).toContain('Install');
    expect(manualSteps('other', 'chrome')).toHaveLength(1);
  });
  it('explains why: reminders on an iPhone need it', () => {
    expect(whyInstall('ios')).toContain('Home Screen');
    expect(whyInstall('android')).not.toContain('only arrive');
  });
});

describe('when the banner shows', () => {
  const now = 1_800_000_000_000;
  const base = { platform: 'android' as const, standalone: false, installed: false, dismissedRaw: null, nowMs: now };
  it('shows on phones that have not installed it and have not said not now', () => {
    expect(shouldShowBanner(base)).toBe(true);
    expect(shouldShowBanner({ ...base, platform: 'ios' })).toBe(true);
  });
  it('is hidden on desktops, when installed, and while a Not now is fresh', () => {
    expect(shouldShowBanner({ ...base, platform: 'other' })).toBe(false);
    expect(shouldShowBanner({ ...base, standalone: true })).toBe(false);
    expect(shouldShowBanner({ ...base, installed: true })).toBe(false);
    expect(shouldShowBanner({ ...base, dismissedRaw: String(now - 1000) })).toBe(false);
  });
  it('comes back after two weeks, and ignores rubbish in storage', () => {
    expect(isDismissed(String(now - DISMISS_MS - 1), now)).toBe(false);
    expect(isDismissed(String(now - DISMISS_MS + 1000), now)).toBe(true);
    expect(isDismissed(String(now + 20_000), now)).toBe(true); // made just after the page's last clock tick
    for (const junk of [null, '', 'soon', 'NaN', String(now + 10 * DISMISS_MS)]) expect(isDismissed(junk, now)).toBe(false);
  });
});
