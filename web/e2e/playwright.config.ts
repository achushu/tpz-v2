// End-to-end scenarios (stack.md S8) through the installed Chrome at tablet,
// laptop and TV sizes. Each device is its own browser context, so each holds
// its own identity (4.6) as a real tablet would.
import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: '.',
  timeout: 240_000,
  expect: { timeout: 10_000 },
  workers: 1,
  retries: 0,
  reporter: [['list']],
  use: {
    channel: 'chrome',
    headless: true,
    trace: 'retain-on-failure',
    actionTimeout: 10_000,
  },
});
