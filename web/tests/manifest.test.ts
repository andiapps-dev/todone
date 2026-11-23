import { existsSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const manifest = JSON.parse(readFileSync('public/manifest.webmanifest', 'utf8')) as {
  share_target: { action: string; method: string; enctype?: string; params: Record<string, string> };
  icons: { src: string }[];
  start_url: string;
  scope: string;
};

describe('the web app manifest', () => {
  it('names how the share target is encoded, which Chrome warns about when it is left out', () => {
    expect(manifest.share_target.method).toBe('GET');
    expect(manifest.share_target.enctype).toBe('application/x-www-form-urlencoded');
  });

  it('still receives a shared title, text and link at /share', () => {
    expect(manifest.share_target.action).toBe('/share');
    expect(manifest.share_target.params).toEqual({ title: 'title', text: 'text', url: 'url' });
  });

  it('points at icons that exist, and starts inside its own scope', () => {
    for (const i of manifest.icons) expect(existsSync(`public${i.src}`), i.src).toBe(true);
    expect(manifest.start_url.startsWith(manifest.scope)).toBe(true);
  });
});
