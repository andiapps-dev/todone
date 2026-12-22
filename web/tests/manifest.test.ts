import { existsSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const manifest = JSON.parse(readFileSync('public/manifest.webmanifest', 'utf8')) as {
  share_target: { action: string; method: string; enctype?: string; params: Record<string, unknown> };
  icons: { src: string }[];
  start_url: string;
  scope: string;
};

describe('the web app manifest', () => {
  it('names how the share target is encoded, which Chrome warns about when it is left out', () => {
    // POST, because files cannot come in an address: the service worker takes them (see sw.template.js) and sends the
    // page on to /share?files=N. The server answers a POST that no worker took (see TestSharePostWithoutAWorker).
    expect(manifest.share_target.method).toBe('POST');
    expect(manifest.share_target.enctype).toBe('multipart/form-data');
  });

  it('still receives a shared title, text and link at /share', () => {
    expect(manifest.share_target.action).toBe('/share');
    expect(manifest.share_target.params).toMatchObject({ title: 'title', text: 'text', url: 'url' });
    const files = (manifest.share_target.params as { files: { name: string; accept: string[] }[] }).files;
    expect(files).toHaveLength(1);
    expect(files[0].name).toBe('files');
    expect(files[0].accept).toContain('image/*');
    expect(files[0].accept).toContain('application/pdf');
  });

  it('points at icons that exist, and starts inside its own scope', () => {
    for (const i of manifest.icons) expect(existsSync(`public${i.src}`), i.src).toBe(true);
    expect(manifest.start_url.startsWith(manifest.scope)).toBe(true);
  });
});
