// Install state shared by the banner, the account menu and the help sheet.

import { detectBrowser, detectPlatform, isDismissed, shouldShowBanner } from './install';
import { isStandalone } from './push';

interface InstallPromptEvent extends Event {
  prompt(): Promise<void>;
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>;
}

const DISMISS_KEY = 'todone.installDismissed';

class Install {
  /** The browser's own install prompt, when it offered one (Android Chrome and friends). */
  private deferred: InstallPromptEvent | null = $state.raw(null);
  installed = $state(false);
  helpOpen = $state(false);
  private dismissedRaw: string | null = $state(null);

  readonly platform = typeof navigator === 'undefined' ? 'other' : detectPlatform(navigator.userAgent, navigator.platform, navigator.maxTouchPoints);
  readonly browser = typeof navigator === 'undefined' ? 'other' : detectBrowser(navigator.userAgent);

  get canPrompt(): boolean {
    return this.deferred !== null;
  }

  /** Already running as an installed app, or installed during this visit. */
  get isInstalled(): boolean {
    return this.installed || (typeof window !== 'undefined' && isStandalone());
  }

  /** Whether the install banner belongs on screen right now. */
  showBanner(nowMs: number): boolean {
    return shouldShowBanner({ platform: this.platform, standalone: this.isInstalled, installed: false, dismissedRaw: this.dismissedRaw, nowMs });
  }

  /** The menu entry: offered whenever it is not installed and there is something to do. */
  get canOfferInstall(): boolean {
    return !this.isInstalled && (this.canPrompt || this.platform !== 'other');
  }

  init(): void {
    try {
      this.dismissedRaw = localStorage.getItem(DISMISS_KEY);
    } catch {
      /* storage blocked: the banner just comes back next time */
    }
    window.addEventListener('beforeinstallprompt', (e) => {
      e.preventDefault(); // keep it for our own button instead of the browser's mini-bar
      this.deferred = e as InstallPromptEvent;
    });
    window.addEventListener('appinstalled', () => {
      this.installed = true;
      this.deferred = null;
    });
  }

  /** Show the browser's install dialog, or the steps if it has none. */
  async start(): Promise<void> {
    const d = this.deferred;
    if (!d) {
      this.helpOpen = true;
      return;
    }
    this.deferred = null; // a prompt can be used once
    try {
      await d.prompt();
      const { outcome } = await d.userChoice;
      if (outcome === 'accepted') this.installed = true;
    } catch {
      this.helpOpen = true;
    }
  }

  dismiss(nowMs = Date.now()): void {
    this.dismissedRaw = String(nowMs);
    try {
      localStorage.setItem(DISMISS_KEY, this.dismissedRaw);
    } catch {
      /* ignore */
    }
  }

  isDismissedNow(nowMs: number): boolean {
    return isDismissed(this.dismissedRaw, nowMs);
  }
}

export const install = new Install();
