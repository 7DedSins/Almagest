import type { BookPage, BookSummary, CredentialItem, Library, SignIn } from '../../src/lib/api/types';
import { expect, signIn, test, useServer } from './fixtures';

let token: string;
let science: Library;
let scienceBook: BookSummary;

useServer(async (server) => {
	server.books('Novels', 60);
	server.books('Science', 20);
	token = await server.ready('Novels', 'Science');
	const libraries = await server.ask('GET', '/libraries', undefined, token);
	expect(libraries.status).toBe(200);
	const library = (libraries.data.items as Library[]).find(({ name }) => name === 'Science');

	if (!library) {
		throw new Error('The Science library is missing');
	}

	science = library;
	const books = await server.ask('GET', '/books?library=' + encodeURIComponent(science.id), undefined, token);
	expect(books.status).toBe(200);
	const book = (books.data as BookPage).items.find(({ series }) => series.length > 0);

	if (!book) {
		throw new Error('The Science library needs a book in a series');
	}

	scienceBook = book;
});

test('an unplugged library keeps its books and names the storage that is off', async ({ page, server }) => {
	const book = scienceBook;
	const series = book.series[0];
	const bookPath = '/book/' + encodeURIComponent(book.id);
	const seriesPath = '/series/' + encodeURIComponent(series.id);
	const home = await server.ask('GET', '/home', undefined, token);
	const pages = [
		{ path: '/', heading: home.data.newest[0].title },
		{ path: '/library/' + encodeURIComponent(science.id), heading: 'Science' },
		{ path: '/books', heading: 'Library' },
		{ path: bookPath, heading: book.title },
		{ path: seriesPath, heading: series.name },
		{ path: '/search', heading: 'Search' }
	];
	const main = page.getByRole('main');
	const notice = main.getByText(/The storage of “Science” does not answer\./);
	const bookLink = main.getByRole('link', { name: book.title }).and(page.locator(`a[href="${bookPath}"]`));
	await signIn(page, server.owner);
	server.unplug('Science');

	async function visit(path: string, heading: string) {
		await page.goto(path);
		await expect(main.getByRole('heading', { name: heading, exact: true, level: 1 })).toBeVisible();

		if (path === '/search') {
			await page.getByLabel('Title, author or series').fill(book.title);
			await expect(bookLink).toBeVisible();
		} else if (path === bookPath) {
			await expect(main.getByRole('link', { name: book.authors[0].name, exact: true })).toBeVisible();
		} else if (path === seriesPath) {
			await expect(bookLink).toBeVisible();
		} else if (path === '/') {
			await expect(main.getByRole('region', { name: 'New series' }).getByRole('listitem').first()).toBeVisible();
		} else {
			await expect(main.getByRole('listitem').first()).toBeVisible();
		}
	}

	try {
		await server.scan(token);

		for (const { path, heading } of pages) {
			await test.step(`${heading} with storage off`, async () => {
				await visit(path, heading);
				await expect(notice).toBeVisible();
			});
		}
	} finally {
		server.plug('Science');
		await server.scan(token);
	}

	await expect(notice).toBeHidden({ timeout: 30_000 });
	await expect(bookLink).toBeVisible();

	for (const { path, heading } of pages) {
		await test.step(`${heading} with storage back`, async () => {
			await visit(path, heading);
			await expect(notice).toBeHidden();
		});
	}
});

test('an open shelf keeps its books when the server stops answering', async ({ page, server }) => {
	await page.setViewportSize({ width: 820, height: 800 });
	await signIn(page, server.owner);
	await page.goto('/books?view=books');
	const main = page.getByRole('main');
	const cards = main.getByRole('listitem');
	await expect(cards).toHaveCount(60);
	const links = cards.getByRole('link');
	const shown = await links.evaluateAll((links) => links.map((link) => link.getAttribute('href')));
	await main.getByRole('navigation', { name: 'Libraries' }).getByRole('link', { name: 'Science' }).click();
	await expect(main.getByRole('heading', { name: 'Science', exact: true })).toBeVisible();
	await expect(cards.first()).toBeVisible();

	const api = '**/api/**';
	await page.route(api, (route) => route.abort());
	// Back returns to the shelf that already has books, and scrolling asks for the rest.
	await page.goBack();
	await expect(page).toHaveURL(server.url + '/books?view=books');
	await expect(cards).toHaveCount(shown.length);
	// A check at the end alone would miss an empty shelf drawn during the retry.
	const shelf = await main.evaluateHandle((element) => {
		let emptied = false;
		const observer = new MutationObserver(() => {
			emptied ||= !element.querySelector('a[href^="/book/"]');
		});
		observer.observe(element, { childList: true, subtree: true });

		return { observer, wasEmpty: () => emptied };
	});
	await cards.last().scrollIntoViewIfNeeded();
	// The libraries above can say the same with a button of their own, so look only around the books.
	const books = main.locator('.list');
	const notice = books.getByText(/Almagest did not answer/);
	await expect(notice).toBeVisible();
	await expect(cards).toHaveCount(shown.length);
	await expect(cards.last()).toBeInViewport();
	expect(await links.evaluateAll((links) => links.map((link) => link.getAttribute('href')))).toEqual(shown);
	const retry = books.getByRole('button', { name: 'Try again' });
	await expect(retry).toBeVisible();
	await page.unroute(api);
	await retry.click();
	await expect(notice).toBeHidden();
	await expect(cards).toHaveCount(80);
	expect(await links.evaluateAll((links, count) => links.slice(0, count).map((link) => link.getAttribute('href')), shown.length)).toEqual(shown);
	expect(await shelf.evaluate(({ observer, wasEmpty }) => {
		observer.disconnect();

		return wasEmpty();
	})).toBe(false);
});

test('ending this browser sign-in elsewhere clears the open library', async ({ page, server }) => {
	const events = page.waitForResponse((response) => response.url() === server.url + '/api/v1/events' && response.ok());
	await signIn(page, server.owner);
	const main = page.getByRole('main');
	await expect(main.getByRole('region', { name: 'New series' }).getByRole('listitem').first()).toBeVisible();
	await events;
	const me = await page.request.get('/api/v1/auth/me');
	expect(me.status()).toBe(200);
	const { credential } = (await me.json()) as SignIn;
	const list = await server.ask('GET', '/credentials', undefined, token);
	expect(list.status).toBe(200);
	const session = (list.data.items as CredentialItem[]).find(({ id, kind }) => kind === 'session' && id === credential.id);

	if (!session) {
		throw new Error('The browser sign-in is missing');
	}

	const ended = await server.ask('DELETE', '/credentials/' + encodeURIComponent(session.id), undefined, token);
	expect(ended.status).toBe(204);
	await expect(page.getByRole('button', { name: 'Sign in' })).toBeVisible({ timeout: 30_000 });
	await expect(page.getByRole('navigation', { name: 'Main' })).toHaveCount(0);
	await expect(main.getByRole('link', { name: 'Open the book' })).toHaveCount(0);
	await expect(main.getByRole('listitem')).toHaveCount(0);
});

test('an unknown proxy notice names the server setting', async ({ page }) => {
	await page.route('**/api/**', (route) => route.fulfill({
		status: 403,
		contentType: 'application/problem+json',
		json: { type: 'urn:almagest:problem:proxy-not-trusted', title: 'Unknown reverse proxy', status: 403 }
	}));
	await page.goto('/');
	const notice = page.getByRole('alert');
	await expect(notice).toContainText('reverse proxy that Almagest does not know');
	await expect(notice.getByText('server.trusted_proxies', { exact: true })).toBeVisible();
});
