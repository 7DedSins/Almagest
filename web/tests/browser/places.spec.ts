import type { Browser, Page } from '@playwright/test';
import type { Book, BookPage, BookState, NewAccount, Place } from '../../src/lib/api/types';
import { chapter, expect, seen, signIn, test, useServer, watch } from './fixtures';
import type { Almagest } from './server';

let bookPath: string;
let readerPath: string;
let progressPath: string;
let statePath: string;
let ownerToken: string;

useServer(async (server) => {
	server.reading('Reading');
	ownerToken = await server.ready('Reading');
	const { data } = await server.ask('GET', '/books', undefined, ownerToken);
	const book = (data as BookPage).items.find(({ title }) => title === 'Reading test');
	if (!book) throw new Error('The library needs the reading test book.');

	const id = encodeURIComponent(book.id);
	const details = (await server.ask('GET', '/books/' + id, undefined, ownerToken)).data as Book;
	const edition = details.editions.find(({ format }) => format === 'EPUB');
	if (!edition) throw new Error('The reading test book needs an EPUB edition.');

	const editionId = encodeURIComponent(edition.id);
	bookPath = '/book/' + id;
	readerPath = '/read/' + id + '/' + editionId;
	progressPath = '/editions/' + editionId + '/progress';
	statePath = '/books/' + id + '/state';
});

test.afterEach(({ server }) => {
	expect(server.log()).not.toMatch(/Chapter (?:[1-9]|1[0-2])\b|Missing chapter|chapter\d+\.xhtml/);
});

async function reader(server: Almagest, username: string) {
	const answer = await server.ask('POST', '/users', { username }, ownerToken);
	expect(answer.status).toBe(201);
	const { password } = answer.data as NewAccount;
	const person = { username, password };
	return { person, token: await server.token(person) };
}

async function place(server: Almagest, token: string): Promise<Place> {
	const answer = await server.ask('GET', progressPath, undefined, token);
	expect(answer.status).toBe(200);
	return answer.data;
}

async function status(server: Almagest, token: string): Promise<BookState['status']> {
	const answer = await server.ask('GET', statePath, undefined, token);
	expect(answer.status).toBe(200);
	return answer.data.status;
}

async function open(page: Page): Promise<void> {
	await page.goto(readerPath);
	await expect(page.getByRole('button', { name: 'Contents', exact: true })).toBeVisible();
}

async function contents(page: Page): Promise<void> {
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Contents', exact: true }).click();
}

async function jump(page: Page, number: number): Promise<void> {
	await contents(page);
	await page.getByRole('button', { name: 'Chapter ' + number, exact: true }).click();
	await seen(page, new RegExp('^' + number + '\\.1 '), true);
}

async function turn(page: Page): Promise<void> {
	const progress = page.getByRole('progressbar', { name: 'Read so far' });
	const before = Number(await progress.getAttribute('aria-valuenow'));
	await page.keyboard.press('ArrowRight');
	await expect.poll(async () => Number(await progress.getAttribute('aria-valuenow'))).toBeGreaterThan(before);
}

async function paragraph(page: Page, number: number): Promise<RegExp> {
	const paragraphs = (await chapter(page)).locator('p').filter({ hasText: new RegExp('^' + number + '\\.\\d+ ') });
	const book = await page.locator('.book').boundingBox();
	if (!book) throw new Error('The reading area needs to be visible.');

	for (const line of await paragraphs.all()) {
		const box = await line.boundingBox();
		if (box && box.x >= book.x && box.x + box.width <= book.x + book.width &&
			box.y >= book.y && box.y + box.height <= book.y + book.height) {
			const start = (await line.textContent())?.match(/^\d+\.\d+ /)?.[0];
			if (start) return new RegExp('^' + start.replace('.', '\\.'));
		}
	}

	throw new Error('A paragraph needs to be in view.');
}

async function otherWindow(browser: Browser, server: Almagest, page: Page) {
	const context = await browser.newContext({ baseURL: server.url, reducedMotion: 'reduce', viewport: page.viewportSize() });
	return { context, bad: watch(context, server), page: await context.newPage() };
}

test('closing saves the paragraph, and home and another device resume there', async ({ page, browser, server }) => {
	const { person, token } = await reader(server, 'places-close');
	await signIn(page, person);
	await open(page);
	await seen(page, /^1\.1 /, true);
	expect((await place(server, token)).version).toBe(0);
	await jump(page, 2);
	await turn(page);
	const words = await paragraph(page, 2);

	const context = page.context();
	await page.close({ runBeforeUnload: true });
	await expect.poll(async () => {
		const saved = await place(server, token);
		return saved.locator?.href;
	}).toBe('OEBPS/chapter2.xhtml');

	const home = await context.newPage();
	await home.goto('/');
	await expect(home.getByRole('link', { name: 'About the book' })).toHaveAttribute('href', bookPath);
	await home.getByRole('link', { name: 'Go on reading', exact: true }).click();
	await expect(home).toHaveURL(new RegExp(readerPath + '$'));
	await seen(home, words, true);

	const second = await otherWindow(browser, server, home);
	try {
		await signIn(second.page, person);
		await open(second.page);
		await seen(second.page, words, true);
		expect(second.bad).toEqual([]);
	} finally {
		await second.context.close();
	}
});

for (const choice of ['Go there', 'Stay here']) {
	test('a newer place from a second device offers ' + choice, async ({ page, browser, server }) => {
		const { person, token } = await reader(server, choice === 'Go there' ? 'places-there' : 'places-here');
		await signIn(page, person);
		await open(page);
		await jump(page, 2);
		await expect.poll(async () => (await place(server, token)).version).toBe(1);

		const second = await otherWindow(browser, server, page);
		try {
			await signIn(second.page, person);
			await open(second.page);
			await seen(second.page, /^2\.1 /, true);
			await jump(second.page, 4);
			await expect.poll(async () => (await place(server, token)).version).toBe(2);

			await page.keyboard.press('ArrowRight');
			const dialog = page.getByRole('dialog', { name: 'A newer reading place' });
			await expect(dialog).toBeVisible();
			const here = choice === 'Stay here' ? await paragraph(page, 2) : undefined;
			await dialog.getByRole('button', { name: choice }).click();
			await expect(dialog).toBeHidden();
			if (here) {
				await seen(page, here, true);
				await expect.poll(async () => (await place(server, token)).version).toBe(3);
				expect((await place(server, token)).locator?.href).toBe('OEBPS/chapter2.xhtml');
			} else {
				await seen(page, /^4\.1 /, true);
				expect((await place(server, token)).version).toBe(2);
			}

			expect(second.bad).toEqual([]);
		} finally {
			await second.context.close();
		}
	});
}

test('people have separate places and the reader accepts a chapter and fraction from the API', async ({ page, browser, server }) => {
	const first = await reader(server, 'places-app');
	const other = await reader(server, 'places-other');
	const written = await server.ask('PUT', progressPath, {
		baseVersion: 0,
		locator: { href: 'chapter7.xhtml', type: 'application/xhtml+xml', locations: { progression: .5 } },
		totalProgression: .5
	}, first.token);
	expect(written.status).toBe(200);

	await signIn(page, first.person);
	await open(page);
	await seen(page, /^7\.1 /);
	await expect((await chapter(page)).getByText(/^7\.1 /)).not.toBeInViewport();

	const second = await otherWindow(browser, server, page);
	try {
		await signIn(second.page, other.person);
		await open(second.page);
		await seen(second.page, /^1\.1 /, true);
		await jump(second.page, 3);
		await expect.poll(async () => (await place(server, other.token)).locator?.href).toBe('OEBPS/chapter3.xhtml');
		expect((await place(server, first.token)).locator?.href).toBe('chapter7.xhtml');
		expect(second.bad).toEqual([]);
	} finally {
		await second.context.close();
	}
});

test('the end marks the book finished, Undo starts reading again, and rereading starts at the beginning', async ({ page, server }) => {
	const { person, token } = await reader(server, 'places-end');
	await signIn(page, person);
	await open(page);

	async function end() {
		await contents(page);
		await page.getByRole('slider', { name: 'Go to' }).fill('100');
		await page.getByRole('button', { name: 'Open', exact: true }).click();
		await seen(page, 'This part is missing in the file of the book.', true);
		await page.keyboard.press('PageDown');
		await expect(page.getByText('Marked as finished.')).toBeVisible();
	}

	await end();
	expect(await status(server, token)).toBe('FINISHED');
	const dialog = page.getByRole('dialog', { name: 'The end' });
	await dialog.getByRole('button', { name: 'Undo' }).click();
	await expect(dialog).toBeHidden();
	expect(await status(server, token)).toBe('READING');

	await end();
	await expect.poll(async () => (await place(server, token)).totalProgression).toBeGreaterThanOrEqual(.98);
	await page.goto(bookPath);
	await page.getByRole('link', { name: 'Read again', exact: true }).click();
	await seen(page, /^1\.1 /, true);
	const message = page.getByText('You finished this book. You are reading it again.');
	await expect(message).toBeVisible();
	await turn(page);
	await expect(message).toBeHidden();
	await expect.poll(() => status(server, token)).toBe('READING');
});

test('a failed save is retried when the network returns', async ({ page, server }) => {
	const { person, token } = await reader(server, 'places-offline');
	await signIn(page, person);
	await open(page);
	const progress = '**/api/v1' + progressPath;
	await page.route(progress, (route) => route.request().method() === 'PUT' ? route.abort('internetdisconnected') : route.continue());
	await jump(page, 2);
	const warning = page.getByText('Your place is not saved yet. Almagest keeps trying.');
	await expect(warning).toBeVisible();
	expect((await place(server, token)).version).toBe(0);
	await page.unroute(progress);
	await page.evaluate(() => window.dispatchEvent(new Event('online')));
	await expect.poll(async () => (await place(server, token)).locator?.href).toBe('OEBPS/chapter2.xhtml');
	await expect(warning).toBeHidden();
});
