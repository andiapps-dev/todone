// ToDone in WebKit, Safari's engine, as an iPhone and as Safari on a Mac, and in Chromium as Chrome on an Android phone
// and on a desktop. Run with ../safari.sh, which starts the
// server these tests talk to. WebKit on Linux is not Safari on an iPhone: the installed app, notifications and the
// on-screen keyboard still need a real device.
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './tests',
  workers: 1,
  // GitHub's shared runners are slow enough that a page now and then misses its time; CI allows two retries (a test that
  // passes only on a retry is listed as flaky in the output). Local runs stay at none.
  retries: Number(process.env.SAFARI_RETRIES ?? 0),
  timeout: 45_000,
  expect: { timeout: 8_000 },
  reporter: [['list']],
  outputDir: '/tmp/results/out',
  use: { baseURL: process.env.TODONE_BASE, screenshot: 'only-on-failure' },
  projects: [
    { name: 'iphone', use: { ...devices['iPhone 15'] } },
    { name: 'mac', use: { ...devices['Desktop Safari'] } },
    { name: 'android', use: { ...devices['Pixel 7'] } },
    { name: 'chrome', use: { ...devices['Desktop Chrome'] } },
  ],
});
