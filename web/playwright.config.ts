import { defineConfig, devices } from '@playwright/test';
import { randomBytes } from 'node:crypto';

// Browser tests of the production build: the Go binary serving the API and
// the built web app on one origin (`make e2e` builds it first). The server
// gets a fresh pams_e2e_* database on the cluster in MONGODB_URI (from the
// environment, or server/.env locally); `make e2e` drops it afterwards.
// Set E2E_BASE_URL to test a server that is already running instead.
const port = Number(process.env.E2E_PORT ?? 8091);
const baseURL = process.env.E2E_BASE_URL ?? `http://localhost:${port}`;

export default defineConfig({
  testDir: './e2e',
  testMatch: '**/*.e2e.ts',
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  timeout: 60_000,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL,
    timezoneId: 'Asia/Kolkata',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: process.env.E2E_BASE_URL
    ? undefined
    : {
        command: './bin/pams-api',
        cwd: '../server',
        url: `${baseURL}/healthz`,
        timeout: 120_000,
        stdout: 'ignore',
        env: {
          APP_ENV: 'production',
          APP_PORT: String(port),
          COOKIE_SECURE: 'false', // plain http on localhost
          TRUST_PROXY: '0',
          MONGODB_DB: `pams_e2e_${Date.now()}`,
          JWT_SECRET: randomBytes(32).toString('hex'),
        },
      },
});
