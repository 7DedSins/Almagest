import type { Page } from '@playwright/test';
import type { Book, BookPage, BookSummary } from '../../src/lib/api/types';
import { expect, signIn, test, useServer } from './fixtures';

let token: string;
let inSeries: BookSummary[];

useServer(async (server) => {
	server.books('Novels', 100);
	token = await server.ready('Novels');
	const answer = await server.ask('GET', '/books?limit=100', undefined, token);
	expect(answer.status).toBe(200);
	inSeries = (answer.data as BookPage).items.filter(({ series }) => series.length > 0);
});

const bookPath = (book: BookSummary) => '/book/' + encodeURIComponent(book.id);
const searchField = (page: Page) => page.getByLabel('Title, author or series');

async function showBook(page: Page, book: BookSummary) {
	await page.goto(bookPath(book));
	await expect(page.getByRole('heading', { name: book.title, exact: true })).toBeVisible();
}

test('a hostile title and author appear as letters', async ({ page, server }) => {
	const title = '<img src=x onerror="document.title=\'bad\'">';
	const author = '<b>Bold</b> & Sons';
	await signIn(page, server.owner);
	await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Search' }).click();
	await searchField(page).fill('onerror');
	await page.getByRole('region', { name: 'Books' }).getByRole('link', { name: title }).click();
	await expect(page.getByRole('heading', { level: 1, name: title, exact: true })).toBeVisible();
	await expect(page.getByRole('link', { name: author, exact: true })).toBeVisible();
	await expect(page).toHaveTitle(`${title} - Almagest`);
	await expect(page.locator('img[src="x"]')).toHaveCount(0);
});

test('search remembers results on Back and clears them on reload', async ({ page, server }) => {
	const words = 'tales';
	await signIn(page, server.owner);
	await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Search' }).click();
	const field = searchField(page);
	// The row "New series" is there before somebody types.
	const results = page.getByRole('region', { name: 'Series', exact: true }).getByRole('link');
	const books = page.getByRole('region', { name: 'Books' }).getByRole('link');
	await field.pressSequentially(words);
	await expect(results.first()).toBeVisible();
	await expect(books.first()).toBeVisible();
	await expect(page).toHaveURL(server.url + '/search');
	await expect(page).toHaveTitle('Search - Almagest');
	const saved = await page.evaluate((words) => [localStorage, sessionStorage].some((storage) =>
		Object.entries(storage).some(([key, value]) => key.includes(words) || value.includes(words))), words);
	expect(saved).toBe(false);
	expect(server.log().includes(words)).toBe(false);
	const names = await results.allTextContents();
	const titles = await books.allTextContents();
	const address = await results.first().getAttribute('href');
	await results.first().click();
	await expect(page).toHaveURL(server.url + address);
	await page.goBack();
	await expect(page).toHaveURL(server.url + '/search');
	await expect(field).toHaveValue(words);
	await expect(results).toHaveText(names);
	await expect(books).toHaveText(titles);
	await page.reload();
	await expect(field).toHaveValue('');
	await expect(results).toHaveCount(0);
	await expect(books).toHaveCount(0);
	const missing = 'zzznosuchbookzzz';
	await field.fill(missing);
	await expect(page.getByText(`Nothing found for “${missing}”.`, { exact: true })).toBeVisible();
});

test('the owner can set a series and restore the series from the file', async ({ page, server }) => {
	const book = inSeries[0];
	const original = book.series[0];
	const path = bookPath(book);
	const ownSeries = 'Zzz own series';

	async function savedBook() {
		const answer = await server.ask('GET', '/books/' + encodeURIComponent(book.id), undefined, token);
		expect(answer.status).toBe(200);

		return answer.data as Book;
	}

	await signIn(page, server.owner);
	await showBook(page, book);
	const change = page.getByRole('button', { name: 'Change the series' });
	await change.click();
	const series = page.getByLabel('Series', { exact: true });
	const number = page.getByLabel('Number in the series');
	const save = page.getByRole('button', { name: 'Save', exact: true });
	await series.fill(ownSeries);
	await number.fill('two');
	await save.click();
	await expect(series).toHaveAttribute('aria-invalid', 'true');
	await expect(series).toHaveAccessibleDescription(/Its number can be 2 or 2\.5, or empty/);
	await expect(series).toBeFocused();
	expect(await savedBook()).toMatchObject({ series: book.series, seriesByHand: false });

	await number.fill('2.5');
	await save.click();
	await expect(change).toBeVisible();
	await expect(page.getByText('Set by hand', { exact: true })).toBeVisible();
	await page.getByRole('link', { name: ownSeries, exact: true }).first().click();
	await expect(page.getByRole('heading', { name: ownSeries, exact: true })).toBeVisible();
	const card = page.getByRole('main').getByRole('link', { name: book.title });
	await expect(card).toHaveAttribute('href', path);
	await expect(card.getByText('2.5', { exact: true })).toBeVisible();

	await server.scan(token);
	await showBook(page, book);
	await expect(page.getByRole('link', { name: ownSeries, exact: true }).first()).toBeVisible();
	expect(await savedBook()).toMatchObject({ series: [{ name: ownSeries, number: '2.5' }], seriesByHand: true });
	await change.click();
	await page.getByRole('button', { name: 'Use the series from the file' }).click();
	await expect(change).toBeVisible();
	await server.scan(token);
	await page.reload();
	await expect(page.getByRole('link', { name: original.name, exact: true }).first()).toBeVisible();
	await expect(page.getByText('Set by hand', { exact: true })).toHaveCount(0);
	expect(await savedBook()).toMatchObject({ series: book.series, seriesByHand: false });
});

test('author, series and library links lead to this book', async ({ page, server }) => {
	const book = inSeries[1];
	const main = page.getByRole('main');
	await signIn(page, server.owner);
	await showBook(page, book);

	for (const name of [book.authors[0].name, book.series[0].name, 'Novels']) {
		await test.step(name, async () => {
			await main.getByRole('link', { name, exact: true }).first().click();
			await expect(main.getByRole('heading', { name, exact: true })).toBeVisible();

			if (name === 'Novels') {
				// The library groups series by default, so show the individual books.
				await main.getByText('Books', { exact: true }).click();
			}

			await expect(main.getByRole('link', { name: book.title })).toHaveAttribute('href', bookPath(book));
			await page.goBack();

			if (name === 'Novels') {
				await page.goBack();
			}

			await expect(main.getByRole('heading', { name: book.title, exact: true })).toBeVisible();
		});
	}
});

test('a book is copied once and then downloaded', async ({ page, server }) => {
	await signIn(page, server.owner);
	await showBook(page, inSeries[1]);
	const detail = await server.ask('GET', '/books/' + encodeURIComponent(inSeries[1].id), undefined, token);
	const readable = (detail.data as Book).editions.some(({ format, files }) =>
		(format === 'EPUB' || format === 'KEPUB') && files.some((file) => !file.missing));
	await expect(page.getByRole('link', { name: /^Read(?: EPUB| KEPUB)?$/ })).toHaveCount(readable ? 1 : 0);
	await expect(page.getByText('Not on this server yet.', { exact: false })).toBeVisible();
	const first = page.waitForEvent('download');
	await page.getByRole('button', { name: /^Download / }).click();
	const download = await first;
	expect(download.suggestedFilename()).toMatch(/\.(epub|pdf|mobi|azw3)$/);
	expect(await download.failure()).toBeNull();
	// From now on it is a link, also after the page is loaded again.
	await expect(page.getByRole('link', { name: /^Download / })).toBeVisible();
	await page.reload();
	const second = page.waitForEvent('download');
	await page.getByRole('link', { name: /^Download / }).click();
	expect(await (await second).failure()).toBeNull();
});

test('missing books, series, authors and libraries lead back to the start', async ({ page, server }) => {
	await signIn(page, server.owner);

	for (const kind of ['book', 'series', 'author', 'library']) {
		await test.step(kind, async () => {
			await page.goto(`/${kind}/does-not-exist`);
			await expect(page.getByRole('heading', { name: 'There is nothing at this address.' })).toBeVisible();
			await expect(page.getByRole('link', { name: 'Go to the start page' })).toHaveAttribute('href', '/');
		});
	}
});

test('keyboard focus is outlined on the book page and in the series form', async ({ page, server }) => {
	await signIn(page, server.owner);
	await showBook(page, inSeries[1]);

	async function checkOutlines(controls: ReturnType<Page['getByRole']>) {
		for (const control of await controls.all()) {
			const name = await control.evaluate((element) => element.getAttribute('aria-label') || element.textContent?.trim() || element.getAttribute('name'));
			await test.step(name || 'Field', async () => {
				await page.keyboard.press('Tab');
				// WebKit can leave links out of the Tab order, so focus each control directly.
				await control.focus();
				await expect(control).toBeFocused();
				const outline = await control.evaluate((element) => {
					const { outlineStyle, outlineWidth } = getComputedStyle(element);

					return outlineStyle !== 'none' && Number.parseFloat(outlineWidth) > 0;
				});
				expect(outline).toBe(true);
			});
		}
	}

	await checkOutlines(page.getByRole('link').or(page.getByRole('button')).or(page.getByText('Files', { exact: true })));
	const change = page.getByRole('button', { name: 'Change the series' });
	await change.focus();
	await page.keyboard.press('Enter');
	await expect(page.getByLabel('Number in the series')).toBeVisible();
	await checkOutlines(page.getByLabel('Series', { exact: true }).or(page.getByLabel('Number in the series')).or(page.getByRole('main').getByRole('button')));
});
