import { describe, expect, it } from 'vitest';
import { compareVersions, describeMismatch, judgeBuild, STILL_MISMATCHED } from '../src/lib/buildcheck';

const app = { build: '1.9.0-aaa', version: '1.9.0' };

describe('is this page the build the server is serving?', () => {
  it('is, when the build is the same: nothing is said', () => {
    expect(judgeBuild(app, { build: '1.9.0-aaa', version: '1.9.0' })).toBeNull();
    expect(judgeBuild(app, { build: '1.9.0-aaa', version: null })).toBeNull();
  });

  it('cannot tell when the server does not say which build it runs, so says nothing', () => {
    expect(judgeBuild(app, { build: null, version: '1.9.0' })).toBeNull(); // no app built into it, or an older server
    expect(judgeBuild(app, { build: '', version: '9.9.9' })).toBeNull();
    expect(judgeBuild({ build: '', version: '1.9.0' }, { build: 'x', version: '1.9.0' })).toBeNull(); // a page with no identity
  });

  it('is not, and the page is older: a newer release is running', () => {
    expect(judgeBuild(app, { build: '1.9.1-bbb', version: '1.9.1' })).toMatchObject({ kind: 'older' });
    expect(judgeBuild(app, { build: '2.0.0-bbb', version: '2.0.0' })).toMatchObject({ kind: 'older' });
    expect(judgeBuild(app, { build: '1.10.0-bbb', version: '1.10.0' })).toMatchObject({ kind: 'older' }); // numbers, not text: 10 > 9
  });

  it('is not, and the page is newer: the server was rolled back or has not been updated', () => {
    expect(judgeBuild(app, { build: '1.8.5-bbb', version: '1.8.5' })).toMatchObject({ kind: 'newer' });
    expect(judgeBuild({ build: '1.10.0-x', version: '1.10.0' }, { build: '1.9.9-y', version: '1.9.9' })).toMatchObject({ kind: 'newer' });
  });

  it('is not, and it is the same release: a rebuild (dev is rebuilt without a new number)', () => {
    expect(judgeBuild(app, { build: '1.9.0-bbb', version: '1.9.0' })).toMatchObject({ kind: 'rebuilt' });
    expect(judgeBuild(app, { build: '1.9.0-bbb', version: null })).toMatchObject({ kind: 'rebuilt' }); // the release was not reported
    expect(judgeBuild(app, { build: '1.9.0-bbb', version: 'banana' })).toMatchObject({ kind: 'rebuilt' }); // or not a number
  });

  it('carries both sides, for the message', () => {
    expect(judgeBuild(app, { build: '1.9.1-bbb', version: '1.9.1' })).toEqual({ kind: 'older', app, server: { build: '1.9.1-bbb', version: '1.9.1' } });
  });
});

describe('comparing release numbers', () => {
  it('orders them as numbers', () => {
    expect(compareVersions('1.9.0', '1.9.0')).toBe(0);
    expect(compareVersions('1.9.0', '1.9.1')).toBeLessThan(0);
    expect(compareVersions('1.9.1', '1.9.0')).toBeGreaterThan(0);
    expect(compareVersions('1.9.9', '1.10.0')).toBeLessThan(0);
    expect(compareVersions('2.0.0', '1.99.99')).toBeGreaterThan(0);
  });
  it('says nothing when either is not a release number', () => {
    expect(compareVersions('dev', '1.9.0')).toBe(0);
    expect(compareVersions('1.9.0', '')).toBe(0);
  });
  it('reads the start of a number with a suffix', () => {
    expect(compareVersions('1.9.0-dirty', '1.9.1')).toBeLessThan(0);
  });
});

describe('what the person is told', () => {
  it('says plainly that the page is out of date, and that nothing is lost', () => {
    const t = describeMismatch(judgeBuild(app, { build: '1.9.1-b', version: '1.9.1' })!);
    expect(t.title).toBe('ToDone has been updated');
    expect(t.body).toContain('out of date');
    expect(t.body).toContain('this page is 1.9.0, the server is 1.9.1');
    expect(t.body).toContain('could save things the wrong way round');
    expect(t.body).toContain('Nothing you have done is lost');
  });
  it('says so when the page is newer than the server', () => {
    const t = describeMismatch(judgeBuild(app, { build: '1.8.5-b', version: '1.8.5' })!);
    expect(t.title).toBe('This page and the server do not match');
    expect(t.body).toContain('newer than the server');
  });
  it('says rebuilt when it is the same release, and does not invent numbers', () => {
    const t = describeMismatch(judgeBuild(app, { build: '1.9.0-b', version: '1.9.0' })!);
    expect(t.title).toBe('ToDone has been rebuilt');
    expect(t.body).not.toContain('this page is');
    expect(t.body).toContain('Nothing you have done is lost');
  });
  it('explains what to do when reloading did not help', () => {
    expect(STILL_MISMATCHED).toContain('keeping the old app files');
    expect(STILL_MISMATCHED).toContain('safe');
  });
});
