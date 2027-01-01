import type { Locator, Page } from '@playwright/test';
import type { BookPage } from '../../src/lib/api/types';
import { expect, signIn, test, useServer } from './fixtures';

let token: string;

useServer(async (server) => {
	server.books('Novels', 500);
	token = await server.ready('Novels');
});

const cardsOn = (page: Page) => page.getByRole('main').getByRole('listitem');

async function nextCards(page: Page, cards: Locator, before: number) {
	await cards.nth(before - 1).scrollIntoViewIfNeeded();
	await expect.poll(() => cards.count()).toBeGreaterThan(before);
}

function firstFullCard(cards: Locator) {
	return cards.getByRole('link').evaluateAll((links) => links.find((link) => {
		const box = link.getBoundingClientRect();

		return box.width > 0 && box.height > 0 && box.top >= 0 && box.bottom <= innerHeight &&
			box.left >= 0 && box.right <= document.documentElement.clientWidth;
	})?.getAttribute('href'));
}

test('the folders have 500 books on 150 different cards, and the series are another view', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Library' }).click();
	const cards = cardsOn(page);
	const more = page.getByRole('button', { name: 'Show more' });
	const loading = page.getByRole('main').getByRole('status');
	// The home page has cards too, so wait until it is gone.
	await expect(page.getByRole('heading', { name: 'Library', exact: true })).toBeVisible();
	await expect(cards.first()).toBeVisible();

	for (;;) {
		const before = await cards.count();
		await cards.nth(before - 1).scrollIntoViewIfNeeded();

		// The loading status is on the page even while the word is hidden.
		await expect.poll(async () => {
			if ((await cards.count()) > before) {
				return true;
			}

			return (await more.or(loading).count()) === 0;
		}).toBe(true);

		if ((await cards.count()) === before) {
			break;
		}
	}

	// Each author has a folder. Every seventh book lies beside them, and a folder with one book is shown as the book.
	await expect(cards).toHaveCount(150);
	await expect(more).toBeHidden();
	const links = await cards.getByRole('link').evaluateAll((links) => links.map((link) => link.getAttribute('href')));
	expect(new Set(links).size).toBe(150);
	const folders = links.filter((link) => link?.includes('folder=')).length;
	const books = links.filter((link) => link?.startsWith('/book/')).length;
	expect([folders > 30, folders + books]).toEqual([true, 150]);
	const counts = await cards.getByText(/\d+ books$/).allTextContents();
	expect(counts).toHaveLength(folders);
	// No book is lost: what the folders say and the single books are together all 500.
	expect(counts.reduce((sum, count) => sum + Number.parseInt(count, 10), books)).toBe(500);

	await page.getByText('Series', { exact: true }).click();
	// 55 series that the books name, and three folders. No book names the authors of these three, so nobody can tell that they are no series.
	await expect(cards).toHaveCount(58);
	const series = await cards.getByRole('link').evaluateAll((links) => links.map((link) => link.getAttribute('href')));
	expect(series.every((link) => link?.startsWith('/series/'))).toBe(true);
});

test('going back restores the first fully visible card and the loaded cards', async ({ page, server }) => {
	await page.setViewportSize({ width: 1280, height: 800 });
	await signIn(page, server.owner);
	await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Library' }).click();
	const cards = cardsOn(page);
	await expect(cards.nth(59)).toBeVisible();
	await nextCards(page, cards, 60);
	await nextCards(page, cards, 120);
	// The whole list. With fewer, the next page could arrive between the counting and the click.
	const total = 150;
	await expect(cards).toHaveCount(total);
	await cards.nth(Math.floor(total / 2)).scrollIntoViewIfNeeded();
	await expect.poll(() => firstFullCard(cards)).toBeTruthy();
	const address = await firstFullCard(cards);

	if (!address) {
		throw new Error('There is no fully visible card');
	}

	const card = cards.getByRole('link').and(page.locator(`a[href=${JSON.stringify(address)}]`));
	await card.click();
	await expect(page).toHaveURL(server.url + address);
	await page.goBack();
	await expect(page).toHaveURL(server.url + '/books');
	await expect(cards).toHaveCount(total);
	await expect.poll(() => firstFullCard(cards)).toBe(address);
});

test('view and order survive reload and go back one choice at a time', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.goto('/books?view=series');
	const books = page.getByRole('radio', { name: 'Books' });
	const series = page.getByRole('radio', { name: 'Series' });
	const order = page.getByLabel('Sort by');
	await page.getByText('Books', { exact: true }).click();
	await expect(page).toHaveURL(server.url + '/books?view=books');
	await order.selectOption({ label: 'Newest first' });
	await expect(page).toHaveURL(server.url + '/books?view=books&order=added');
	await page.reload();
	await expect(books).toBeChecked();
	await expect(order).toHaveValue('added');
	await page.goBack();
	await expect(page).toHaveURL(server.url + '/books?view=books');
	await expect(books).toBeChecked();
	await expect(order).toHaveValue('title');
	await page.goBack();
	await expect(page).toHaveURL(server.url + '/books?view=series');
	await expect(series).toBeChecked();
	await expect(order).toHaveValue('title');
	await page.goto('/books');
	await expect(books).toBeChecked();
	await expect(cardsOn(page).first().getByRole('link')).toHaveAttribute('href', /^\/book\//);
});

test('the desktop menu marks one page and the phone menu hides the library list', async ({ page, server }) => {
	const response = await server.ask('GET', '/libraries', undefined, token);
	const [novelLibrary] = response.data.items;
	await page.route('**/api/v1/home', async (route) => {
		const answer = await route.fetch();
		const home = await answer.json();
		await route.fulfill({ response: answer, json: { ...home, libraries: [novelLibrary, { ...novelLibrary, id: 'second', name: 'Other novels' }] } });
	});
	await page.route('**/api/v1/libraries', async (route) => {
		const answer = await route.fetch();
		await route.fulfill({ response: answer, json: { items: [novelLibrary, { ...novelLibrary, id: 'second', name: 'Other novels' }] } });
	});
	await page.setViewportSize({ width: 1280, height: 800 });
	await signIn(page, server.owner);
	const menu = page.getByRole('navigation', { name: 'Main' });
	const libraries = menu.getByRole('list', { name: 'Libraries' });
	const novels = libraries.getByRole('link', { name: 'Novels 500', exact: true });
	await expect(novels).toBeVisible();
	await expect(novels).toHaveAttribute('href', /^\/library\//);
	const targets = [
		{ name: 'Home', path: '/' },
		{ name: 'Library', path: '/books' },
		{ name: 'Novels 500', path: await novels.getAttribute('href') },
		{ name: 'Search', path: '/search' },
		{ name: 'Settings', path: '/settings' }
	];

	for (const { name, path } of targets) {
		const link = menu.getByRole('link', { name, exact: true });
		await link.click();
		await expect(page).toHaveURL(server.url + path);
		await expect(link).toHaveAttribute('aria-current', 'page');
		await expect(menu.getByRole('link').and(page.locator('[aria-current="page"]'))).toHaveCount(1);
	}

	await page.setViewportSize({ width: 375, height: 800 });
	await expect(menu).toBeVisible();
	await expect(libraries).toBeHidden();
});

test('a missing cover is replaced by its title', async ({ page, server }) => {
	const answer = await server.ask('GET', '/books?limit=100', undefined, token);
	expect(answer.status).toBe(200);
	const book = (answer.data as BookPage).items.find(({ cover }) => cover !== null);
	const key = book?.cover?.key;

	if (!book || !key) {
		throw new Error('The library needs a book with a cover');
	}

	await signIn(page, server.owner);
	const covers = '**/api/v1/covers/**';
	await page.route(covers, (route) => route.fulfill({ status: 404 }));
	const failed = page.waitForResponse((response) => response.url().includes(`/covers/${key}/`) && response.status() === 404);
	await page.goto('/book/' + encodeURIComponent(book.id));
	await expect(page.getByRole('heading', { name: book.title, exact: true })).toBeVisible();
	await failed;
	const main = page.getByRole('main');
	await expect(main.locator('[aria-hidden="true"]').getByText(book.title, { exact: true })).toBeVisible();
	await expect(main.locator('img')).toHaveCount(0);
});

// This test adds books to the server shared by this file.
test('a scan updates the open home page without a reload', async ({ page, server }) => {
	const events = page.waitForResponse((response) => response.url() === server.url + '/api/v1/events' && response.ok());
	await signIn(page, server.owner);
	await expect(page.getByText('500 books in 1 library', { exact: true })).toBeVisible();
	await events;
	let navigated = false;
	page.on('framenavigated', (frame) => {
		navigated ||= frame === page.mainFrame();
	});
	server.books('Novels', 510);
	await server.scan(token);
	await expect(page.getByText('510 books in 1 library', { exact: true })).toBeVisible({ timeout: 30_000 });
	expect(navigated).toBe(false);
});
