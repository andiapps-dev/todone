// ToDone in WebKit, Safari's engine, as an iPhone and as Safari on a Mac. Run with ../safari.sh, which starts the
// server these tests talk to. WebKit on Linux is not Safari on an iPhone: the installed app, notifications and the
// on-screen keyboard still need a real device.
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './tests',
  workers: 1,
  retries: 0,
  timeout: 45_000,
  expect: { timeout: 8_000 },
  reporter: [['list']],
  outputDir: '/tmp/results/out',
  use: { baseURL: process.env.TODONE_BASE, screenshot: 'only-on-failure' },
  projects: [
    { name: 'iphone', use: { ...devices['iPhone 15'] } },
    { name: 'mac', use: { ...devices['Desktop Safari'] } },
  ],
});
