import { defineConfig } from '@playwright/test'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
const origin = 'http://localhost:5198'
export default defineConfig({
  testDir: 'tests',
  outputDir: join(tmpdir(), 'pruva-browser-' + process.pid),
  use: {
    baseURL: origin,
    channel: process.env.CHROME_CHANNEL || undefined,
    viewport: { width: 390, height: 844 },
  },
  webServer: { command: 'npm run dev -- --port 5198', url: origin },
})
