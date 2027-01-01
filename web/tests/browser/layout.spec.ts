import { checkAccess, expect, sideways, signIn, test, useServer } from './fixtures';
import { pages, prepare, visit } from './pages';

useServer(prepare);

for (const width of [320, 375, 820, 1280]) {
	test(`pages fit at ${width}, Night sky`, async ({ page, server }) => {
		await page.setViewportSize({ width, height: 800 });
		await signIn(page, server.owner);

		for (const destination of pages) {
			await test.step(`${destination.name}, ${width}, Night sky`, async () => {
				await visit(page, destination);
				expect(await sideways(page)).toBe(0);
			});
		}
	});
}

const themes = [
	{ label: 'Night sky', value: 'celestial' },
	{ label: 'Black', value: 'amoled' },
	{ label: 'Paper', value: 'parchment' }
];

for (const width of [375, 1280]) {
	for (const { label, value } of themes) {
		test(`pages pass accessibility checks at ${width}, ${label}`, async ({ page, server }) => {
			test.slow();
			await page.setViewportSize({ width, height: 800 });
			await page.addInitScript((theme) => localStorage.setItem('almagest-theme', theme), value);
			await signIn(page, server.owner);

			for (const destination of pages) {
				await test.step(`${destination.name}, ${width}, ${label}`, async () => {
					await visit(page, destination);
					await expect(page.locator('html')).toHaveAttribute('data-theme', value);
					expect(await checkAccess(page)).toEqual([]);
				});
			}
		});
	}
}

for (const width of [375, 820, 1280]) {
	const side = width === 375 ? 'bottom' : 'left';

	test(`the menu sits at the ${side} at ${width}, Night sky`, async ({ page, server }) => {
		await page.setViewportSize({ width, height: 800 });
		await signIn(page, server.owner);
		await visit(page, pages[1]);
		const menu = page.getByRole('navigation', { name: 'Main' });
		await expect(menu).toBeInViewport();
		const box = await menu.boundingBox();
		const content = await page.getByRole('main').boundingBox();

		if (!box || !content) {
			throw new Error('The menu and the content must both be drawn');
		}

		if (side === 'bottom') {
			expect(box.y + box.height).toBeCloseTo(788, 0);
			expect(box.x).toBeCloseTo(12, 0);
			expect(box.width).toBeCloseTo(content.width - 24, 0);

			await page.setViewportSize({ width, height: 400 });
			await expect(page.locator('.menu')).toHaveCSS('position', 'static');
		} else {
			expect(box.x).toBe(0);
			expect(box.y).toBe(0);
			expect(box.x + box.width).toBeLessThanOrEqual(content.x);
		}
	});
}

test('the first keyboard stop skips into the main content', async ({ page, server, browserName }) => {
	await signIn(page, server.owner);
	await visit(page, pages[0]);
	const skip = page.getByRole('link', { name: 'Skip to the content' });

	if (browserName === 'webkit') {
		// WebKit can leave links out of its Tab order. Check the order in the page before focusing the link.
		const stops = page.locator('a[href], button, input, select, textarea, [tabindex]').filter({ visible: true });
		const first = stops.and(page.locator(':not([tabindex="-1"]):not(:disabled)')).first();
		await expect(first).toHaveAccessibleName('Skip to the content');
		await skip.focus();
	} else {
		await page.keyboard.press('Tab');
	}

	await expect(skip).toBeFocused();
	await page.keyboard.press('Enter');
	await expect(page.getByRole('main')).toBeFocused();
	await expect(page).toHaveURL(server.url + '/#content');
});
