// Is this page the build the server is serving now? Pure, so the rules are unit tested.
//
// A page that stays open keeps running the code it loaded with. When the server is updated underneath it, the old page
// can write things the way the old version did to data the new version understands differently: the kind of mismatch
// that quietly damages data. Every reply from the server carries the build it came from; the page was built with its own
// identity; if they differ the page says so, plainly, and stops sending changes until it is reloaded. Edits already made
// are kept on the device and are sent by the new page.

export interface BuildInfo {
  /** One value per build of the app (two builds of the same release differ: rebuilding for dev). */
  build: string;
  /** The release number, "1.9.0". */
  version: string;
}

export type MismatchKind =
  /** This page is an older release than the server. */
  | 'older'
  /** This page is a newer release than the server (the server was rolled back, or has not been updated yet). */
  | 'newer'
  /** The same release, a different build (a rebuild for dev, say). */
  | 'rebuilt';

export interface Mismatch {
  kind: MismatchKind;
  app: BuildInfo;
  server: { build: string; version: string | null };
}

/** Compare "1.9.0" with "1.10.2": negative if a is older, positive if newer, 0 if equal or not comparable. */
export function compareVersions(a: string, b: string): number {
  const parse = (v: string): number[] | null => {
    const m = /^(\d+)\.(\d+)\.(\d+)/.exec(v);
    return m ? [Number(m[1]), Number(m[2]), Number(m[3])] : null;
  };
  const x = parse(a);
  const y = parse(b);
  if (!x || !y) return 0;
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] - y[i];
  return 0;
}

/**
 * Whether the server's reply says this page is not the build the server serves. A server that does not say which
 * build it serves (no app built into it, or an older server) cannot be compared with, so nothing is claimed.
 */
export function judgeBuild(app: BuildInfo, server: { build: string | null; version: string | null }): Mismatch | null {
  if (!server.build || !app.build) return null;
  if (server.build === app.build) return null;
  let kind: MismatchKind = 'rebuilt';
  if (server.version) {
    const c = compareVersions(app.version, server.version);
    if (c < 0) kind = 'older';
    else if (c > 0) kind = 'newer';
  }
  return { kind, app, server: { build: server.build, version: server.version } };
}

/** What to tell the person, in plain words. */
export function describeMismatch(m: Mismatch): { title: string; body: string } {
  const versions = m.server.version && m.server.version !== m.app.version ? ` (this page is ${m.app.version}, the server is ${m.server.version})` : '';
  const keep = 'Nothing you have done is lost: it is kept on this device and is sent once the page has reloaded.';
  switch (m.kind) {
    case 'older':
      return {
        title: 'ToDone has been updated',
        body: `This page is out of date${versions}. Carrying on with it could save things the wrong way round and damage your lists. Reload to get the new version. ${keep}`,
      };
    case 'newer':
      return {
        title: 'This page and the server do not match',
        body: `This page is newer than the server${versions}. Carrying on could save things the server does not understand. Reload to fetch what the server is running. ${keep}`,
      };
    default:
      return {
        title: 'ToDone has been rebuilt',
        body: `A different build of ToDone is running on the server than the one in this page. Carrying on with it could save things the wrong way round. Reload to get the current one. ${keep}`,
      };
  }
}

/** Shown when reloading did not help: the browser is holding on to the old files. */
export const STILL_MISMATCHED =
  'The page reloaded but is still not the build the server is running: your browser is keeping the old app files. Clearing them is safe (your lists and anything not yet sent stay on this device).';
