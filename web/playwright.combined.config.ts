/// <reference types="node" />
import { defineConfig, devices } from '@playwright/test';

// A34 and A35 on the combined test stack: the radio beside a real
// PagerArchive release, both signing in through PagerArchive's Authentik.
// scripts/ci/e2e-combined.sh starts it and sets RA_COMBINED_PROXY, the edge
// the browser reaches radio.example.test, pager.example.test and
// auth.example.test through, as its HTTP proxy. The other configs leave
// *.combined.spec.ts alone.
export default defineConfig({
	testDir: 'tests',
	testMatch: '*.combined.spec.ts',
	// One story, in order: the users each step needs are the earlier
	// steps', and a deactivated user stays so. A retry would start again
	// with the first admin already made, so there is none.
	fullyParallel: false,
	workers: 1,
	retries: 0,
	globalTimeout: process.env.CI ? 15 * 60_000 : 0,
	timeout: 180_000,
	reporter: [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]],
	use: {
		baseURL: 'http://radio.example.test',
		proxy: { server: process.env.RA_COMBINED_PROXY ?? 'http://127.0.0.1:1' },
		trace: 'retain-on-failure',
		screenshot: 'only-on-failure'
	},
	// Authentik's and PagerArchive's pages are the same in every browser;
	// Chromium is enough for what the two apps share.
	projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }]
});
