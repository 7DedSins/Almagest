import { defineConfig, devices } from '@playwright/test';

// The browser tests start the real program with made-up books. See tests/browser/server.ts.
export default defineConfig({
	testDir: 'tests/browser',
	outputDir: 'test-results',
	// Every file has a server of its own, so files can run side by side. GitHub's computers have four processors.
	workers: 3,
	fullyParallel: false,
	forbidOnly: !!process.env.CI,
	// A test that is green only at the second try is not a good one. It must be repaired and not repeated.
	retries: 0,
	timeout: 60_000,
	expect: { timeout: 10_000 },
	reporter: process.env.CI ? [['list'], ['github']] : 'list',
	use: {
		// Everything that a failure needs, and nothing of a test that is green.
		trace: 'retain-on-failure',
		screenshot: 'only-on-failure',
		contextOptions: { reducedMotion: 'reduce' }
	},
	projects: [
		{ name: 'chromium', use: { ...devices['Desktop Chrome'], channel: process.env.TEST_CHANNEL } },
		{ name: 'firefox', use: devices['Desktop Firefox'] },
		// The engine of Safari, on every iPhone and iPad.
		{ name: 'webkit', use: devices['Desktop Safari'] }
	]
});
