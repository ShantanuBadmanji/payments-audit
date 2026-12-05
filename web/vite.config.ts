import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    strictPort: true,
    // The browser talks only to Vite; /api is forwarded to the Go server so
    // auth cookies are first-party and no CORS is needed.
    proxy: {
      '/api': { target: 'http://localhost:8080' },
    },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
    css: false,
    restoreMocks: true,
    unstubGlobals: true,
    // Page tests drive whole flows with userEvent across parallel workers;
    // give them headroom so a busy machine doesn't cause false failures.
    testTimeout: 20_000,
    // Each worker holds its own jsdom + Mantine (~200 MB). One per CPU core
    // swaps on small machines (e.g. a 3 GB WSL VM) and stalls the whole run.
    maxWorkers: 4,
  },
});
