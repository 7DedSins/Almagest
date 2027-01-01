import type { Page } from '@playwright/test';
import type { Book, BookPage } from '../../src/lib/api/types';
import type { Almagest } from './server';
import { chapter, checkAccess, expect, seen, sideways, signIn, test, useServer } from './fixtures';

let bookPath: string;
let readerPath: string;
let progressPath: string;

useServer(async (server) => {
	server.reading('Reading');
	const token = await server.ready('Reading');
	const books = (await server.ask('GET', '/books', undefined, token)).data as BookPage;
	const book = books.items.find(({ title }) => title === 'Reading test');
	if (!book) throw new Error('The library needs the reading test book.');
	bookPath = '/book/' + encodeURIComponent(book.id);
	const detail = (await server.ask('GET', '/books/' + encodeURIComponent(book.id), undefined, token)).data as Book;
	const edition = detail.editions[0];
	readerPath = '/read/' + encodeURIComponent(book.id) + '/' + encodeURIComponent(edition.id);
	progressPath = '/editions/' + encodeURIComponent(edition.id) + '/progress';
});

async function open(page: Page, server: Almagest): Promise<void> {
	const token = await server.token();
	const current = await server.ask('GET', progressPath, undefined, token);
	if (current.data.version > 0) {
		const answer = await server.ask('PUT', progressPath, {
			baseVersion: current.data.version,
			locator: { href: 'OEBPS/chapter1.xhtml', type: 'application/xhtml+xml' },
			totalProgression: 0
		}, token);
		expect(answer.status).toBe(200);
	}

	await page.goto(bookPath);
	await page.getByRole('link', { name: /^(Read|Go on reading)/ }).and(page.locator('a[href="' + readerPath + '"]')).click();
	await expect(page.getByRole('button', { name: 'Contents', exact: true })).toBeVisible();
	await expect((await chapter(page)).getByText(/^1\.1 The moth keeper/)).toBeInViewport();
}

async function contents(page: Page): Promise<void> {
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Contents', exact: true }).click();
}

test('crosses the policy boundary with a fresh document and returns with Back', async ({ page, server }) => {
	await signIn(page, server.owner);
	const reader = page.waitForResponse((response) => response.request().isNavigationRequest() && new URL(response.url()).pathname.startsWith('/read/'));
	await open(page, server);
	expect((await reader).headers()['content-security-policy']).toContain('frame-src blob:');
	await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0);
	expect(await checkAccess(page)).toEqual([]);
	await contents(page);
	expect(await checkAccess(page)).toEqual([]);
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Reading appearance' }).click();
	expect(await checkAccess(page)).toEqual([]);
	await page.keyboard.press('Escape');
	await page.evaluate(() => Reflect.set(window, 'readerDocument', true));
	await page.goBack();
	await expect(page.getByRole('heading', { name: 'Reading test' })).toBeVisible();
	expect(await page.evaluate(() => Reflect.get(window, 'readerDocument'))).toBeUndefined();
	const response = await page.request.get(bookPath);
	expect(response.headers()['content-security-policy']).toContain("frame-ancestors 'none'");
	await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
});

test('turns with the keyboard, the click zones and the wheel', async ({ page, server }) => {
	await signIn(page, server.owner);
	await open(page, server);
	const first = (await chapter(page)).getByText(/^1\.1 The moth keeper/);
	await page.keyboard.press('ArrowRight');
	await expect(first).not.toBeInViewport();
	await page.keyboard.press('ArrowLeft');
	await expect(first).toBeInViewport();
	const box = (await page.locator('.pages').boundingBox())!;
	await page.mouse.click(box.x + box.width * 0.9, box.y + box.height * 0.5);
	await expect(first).not.toBeInViewport();
	await page.mouse.click(box.x + box.width * 0.1, box.y + box.height * 0.5);
	await expect(first).toBeInViewport();
	await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
	await page.mouse.wheel(0, 130);
	await expect(first).not.toBeInViewport();
});

test('follows internal links, offers a return and displays outside addresses as text', async ({ page, server }) => {
	await signIn(page, server.owner);
	await open(page, server);
	let frame = await chapter(page);
	const address = page.url();
	await frame.getByText('Visit the outside website').click();
	const dialog = page.getByRole('dialog', { name: 'This link leads out of the book' });
	await expect(dialog.getByText('https://example.org/')).toBeVisible();
	await dialog.getByRole('button', { name: 'Close' }).click();
	expect(page.url()).toBe(address);
	await frame.getByRole('link', { name: 'Visit the painted bridge' }).click();
	await seen(page, /^5\.17 /);
	frame = await chapter(page);
	await expect(frame.getByText(/^5\.17 /)).toBeInViewport();
	await page.getByRole('button', { name: /^Back to \d+ %$/ }).click();
	await seen(page, /^1\.1 /);
});

test('jumps from the contents and opens legacy and missing chapters', async ({ page, server }) => {
	await signIn(page, server.owner);
	await open(page, server);
	await contents(page);
	await expect(page.getByRole('button', { name: 'Chapter 1', exact: true })).toHaveAttribute('aria-current', 'location');
	await page.getByRole('button', { name: 'Chapter 2', exact: true }).click();
	await seen(page, /The\slantern burned/);
	await contents(page);
	await page.getByRole('button', { name: 'Chapter 7', exact: true }).click();
	await seen(page, /caf\u00e9 took one \u20ac/);
	await contents(page);
	await page.getByRole('slider', { name: /Go to/ }).fill('100');
	await page.getByRole('button', { name: 'Open', exact: true }).click();
	await seen(page, 'This part is missing in the file of the book.');
	await page.keyboard.press('PageDown');
	await expect(page.getByRole('dialog', { name: 'The end' })).toBeVisible();
	await expect(page.getByText('Marked as finished.')).toBeVisible();
	await page.getByRole('button', { name: 'Undo' }).click();
});

test('keeps the words in view and remembers appearance at 320 pixels', async ({ page, server }) => {
	await page.setViewportSize({ width: 320, height: 760 });
	await signIn(page, server.owner);
	await open(page, server);
	await page.getByRole('button', { name: 'Reading appearance' }).click();
	await page.getByRole('button', { name: 'Sepia', exact: true }).click();
	await page.getByRole('slider', { name: /Letters/ }).fill('200');
	await expect((await chapter(page)).locator('html')).toHaveCSS('font-size', '32px');
	await page.keyboard.press('Escape');
	await expect((await chapter(page)).getByText(/^1\.1 /)).toBeInViewport();
	expect(await sideways(page)).toBe(0);
	await page.reload();
	await expect(page.getByRole('button', { name: 'Reading appearance' })).toBeVisible();
	await expect((await chapter(page)).locator('html')).toHaveCSS('font-size', '32px');
	await expect((await chapter(page)).locator('html')).toHaveCSS('background-color', 'rgb(244, 236, 216)');
});

test('scrolls the current chapter and offers the next one at the edge', async ({ page, server }) => {
	await signIn(page, server.owner);
	await open(page, server);
	await page.getByRole('button', { name: 'Reading appearance' }).click();
	await page.getByRole('button', { name: 'Scrolling', exact: true }).click();
	await page.keyboard.press('Escape');
	await page.keyboard.press('End');
	await page.getByRole('button', { name: 'Next chapter', exact: true }).click();
	await seen(page, /^2\.1 /);
});

test('keeps the same words in view in the middle of a long chapter', async ({ page, server }) => {
	await page.setViewportSize({ width: 375, height: 700 });
	await signIn(page, server.owner);
	await open(page, server);
	await (await chapter(page)).getByRole('link', { name: 'Visit the painted bridge' }).click();
	await seen(page, /^5\.17 /);
	const words = (await chapter(page)).getByText(/^5\.17 /);
	await expect(words).toBeInViewport();
	await page.getByRole('button', { name: 'Reading appearance' }).click();

	// The first paragraph on the page, for example 5.15.
	const first = await (await chapter(page)).evaluate(() => {
		const shown = (box: DOMRect) => box.left + window.frameElement!.getBoundingClientRect().left;
		return [...document.querySelectorAll('p')].find((p) => shown(p.getBoundingClientRect()) >= 0)!.id;
	});

	// Several quick changes, as when somebody pulls the slider, and then the size from before.
	for (const size of [120, 160, 200, 70, 200, 100]) {
		await page.getByRole('slider', { name: 'Letters' }).fill(String(size));
		await expect((await chapter(page)).locator('html')).toHaveCSS('font-size', size * 16 / 100 + 'px');
		await expect((await chapter(page)).locator('#' + first)).toBeInViewport();
	}

	await expect(words).toBeInViewport();
});
