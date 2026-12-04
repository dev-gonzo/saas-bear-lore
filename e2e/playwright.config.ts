import { defineConfig } from '@playwright/test';
export default defineConfig({ testDir: './tests', timeout: 30000, retries: process.env.CI ? 1 : 0, reporter: [['html',{outputFolder:'playwright-report',open:'never'}], ['junit',{outputFile:'test-results/junit.xml'}]], use: { baseURL: process.env.E2E_BASE_URL ?? 'http://localhost:8080', trace:'on-first-retry', screenshot:'only-on-failure' } });
