import { defineConfig } from '@playwright/test'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
const live = process.env.PRUVATEST === 'compose'
const origin = live ? 'http://localhost:8088' : 'http://localhost:5198'
export default defineConfig({
  testDir: 'tests',
  testMatch: live ? '**/compose.spec.ts' : '**/booking.spec.ts',
  outputDir: join(tmpdir(), 'pruva-browser-' + process.pid),
  use: {
    baseURL: origin,
    channel: process.env.CHROME_CHANNEL || undefined,
    viewport: { width: 390, height: 844 },
  },
  webServer: live ? undefined : { command: 'npm run dev -- --port 5198', url: origin },
})
