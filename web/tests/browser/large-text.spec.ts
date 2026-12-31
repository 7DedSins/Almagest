import { expect, sideways, signIn, test, useServer } from './fixtures';
import { pages, prepare, visit } from './pages';

// A person who needs large letters sets them in the browser. 32 pixels is twice the usual 16.
// The setting is given when a browser starts, so this test has a file, and with it a browser, of its own.
test.use({
	launchOptions: [async ({ browserName }, use) => {
		await use(browserName === 'firefox'
			? { firefoxUserPrefs: { 'font.size.variable.x-western': 32 } }
			: { args: browserName === 'chromium' ? ['--blink-settings=defaultFontSize=32'] : [] });
	}, { scope: 'worker' }]
});

useServer(prepare);

test('nothing is cut off with letters of twice the size on the smallest phone', async ({ page, server, browserName }) => {
	await page.setViewportSize({ width: 320, height: 800 });

	if (browserName === 'webkit') {
		// WebKit has no such setting for programs, so the page itself is told.
		await page.addInitScript(() => {
			document.addEventListener('DOMContentLoaded', () => {
				document.documentElement.style.fontSize = '200%';
			}, { once: true });
		});
	}

	await signIn(page, server.owner);

	for (const destination of pages) {
		await test.step(destination.name, async () => {
			await visit(page, destination);
			// Without this line, a browser that ignores the setting would pass with small letters.
			expect(await page.locator('html').evaluate((root) => getComputedStyle(root).fontSize)).toBe('32px');
			expect(await sideways(page)).toBe(0);
			const words = page.getByRole('heading').or(page.getByRole('button')).or(page.getByRole('link'));
			// The letters themselves are measured. The drawn pile behind the cover of a series may reach out of its card.
			const cutOff = await words.evaluateAll((elements) => elements.filter((element) => {
				const letters = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
				const range = document.createRange();
				let right = 0;

				while (letters.nextNode()) {
					range.selectNodeContents(letters.currentNode);
					right = Math.max(right, range.getBoundingClientRect().right);
				}

				// Browsers round parts of a pixel differently.
				return right > element.getBoundingClientRect().right + 1;
			}).map((element) => element.getAttribute('aria-label') || element.textContent?.trim()));
			expect(cutOff).toEqual([]);
		});
	}
});
