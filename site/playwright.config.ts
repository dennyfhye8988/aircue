import { defineConfig } from '@playwright/test';

const wide = { viewport: { width: 1440, height: 900 } }, phone = { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, deviceScaleFactor: 2 };
export default defineConfig({
  testDir: 'tests',
  fullyParallel: true,
  workers: 4,
  use: { baseURL: 'http://127.0.0.1:4179' },
  webServer: { command: 'npx vite preview --host 127.0.0.1 --port 4179 --strictPort', url: 'http://127.0.0.1:4179' },
  // Chrome itself, as Playwright's Chromium can't play these videos.
  projects: [
    { name: 'chrome', use: { channel: 'chrome', ...wide } },
    { name: 'chrome-phone', use: { channel: 'chrome', ...phone } },
    { name: 'safari', use: { browserName: 'webkit', ...wide } },
    { name: 'safari-phone', use: { browserName: 'webkit', ...phone } },
  ],
});
