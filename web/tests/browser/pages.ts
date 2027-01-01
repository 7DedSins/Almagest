import type { Page } from '@playwright/test';
import type { BookPage, BookSummary } from '../../src/lib/api/types';
import { expect } from './fixtures';
import type { Almagest } from './server';

let book: BookSummary;
let inSeries: BookSummary;
let newest: BookSummary;

// prepare makes a small library with every kind of page: a very long title, and a book in a series.
export async function prepare(server: Almagest): Promise<void> {
	server.books('Novels', 60);
	const token = await server.ready('Novels');
	const answer = await server.ask('GET', '/books?limit=100', undefined, token);
	expect(answer.status).toBe(200);
	const { items } = answer.data as BookPage;
	const longTitle = items.find(({ title }) => title.startsWith('Beyond the Lantern River '));
	const seriesBook = items.find(({ series }) => series.length > 0);

	if (!longTitle || !seriesBook) {
		throw new Error('The library needs a long title and a book in a series');
	}

	book = longTitle;
	inSeries = seriesBook;
	newest = (await server.ask('GET', '/home', undefined, token)).data.newest[0];
}

type Destination = {
	name: string;
	path: () => string;
	heading: () => string;
	ready: (page: Page) => Promise<void>;
};

const main = (page: Page) => page.getByRole('main');
const list = async (page: Page) => expect(main(page).getByRole('listitem').first()).toBeVisible();

// path and heading are functions, because the ids are known only after prepare.
export const pages: Destination[] = [
	{
		name: 'Home', path: () => '/', heading: () => newest.title,
		ready: async (page) => {
			// The row asks for its books when it comes near, and then its heading is made anew. So try until the books are there.
			await expect(async () => {
				await main(page).getByRole('heading', { name: 'New series', exact: true }).scrollIntoViewIfNeeded({ timeout: 1000 });
				await expect(main(page).getByRole('region', { name: 'New series' }).getByRole('listitem').first()).toBeVisible({ timeout: 1000 });
			}).toPass();
			await page.getByRole('heading', { level: 1 }).scrollIntoViewIfNeeded();
		}
	},
	{ name: 'Books', path: () => '/books', heading: () => 'Library', ready: list },
	{ name: 'Library', path: () => '/library/' + encodeURIComponent(book.libraryId), heading: () => 'Novels', ready: list },
	{
		name: 'Book', path: () => '/book/' + encodeURIComponent(book.id), heading: () => book.title,
		ready: async (page) => expect(main(page).getByRole('button', { name: 'Change the series' })).toBeVisible()
	},
	{ name: 'Series detail', path: () => '/series/' + encodeURIComponent(inSeries.series[0].id), heading: () => inSeries.series[0].name, ready: list },
	{ name: 'Authors', path: () => '/authors', heading: () => 'Authors', ready: list },
	{
		name: 'Series redirect', path: () => '/series', heading: () => 'Library',
		ready: async (page) => {
			await expect(page).toHaveURL(/\/books\?view=series$/);
			await expect(main(page).getByRole('radio', { name: 'Series' })).toBeChecked();
			await list(page);
		}
	},
	{
		name: 'Search results', path: () => '/search', heading: () => 'Search',
		ready: async (page) => {
			await page.getByLabel('Title, author or series').fill('lantern');
			await expect(main(page).getByRole('region', { name: 'Books' }).getByRole('link').first()).toBeVisible();
		}
	},
	{
		name: 'Settings', path: () => '/settings', heading: () => 'Settings',
		ready: async (page) => expect(main(page).getByRole('navigation', { name: 'Settings' })).toBeVisible()
	},
	...[
		['account', 'Account'], ['appearance', 'Appearance'], ['reading', 'Reading'], ['devices', 'Devices'],
		['keys', 'API keys'], ['apps', 'E-reader apps'], ['api', 'What the API can do'],
		['libraries', 'Libraries and folders'], ['scans', 'Scans'], ['problems', 'Problems'],
		['people', 'People'], ['security', 'Security'], ['storage', 'Storage and copies'],
		['backups', 'Backups'], ['about', 'About']
	].map(([path, title]) => ({
		name: title, path: () => '/settings/' + path, heading: () => title,
		ready: async (page: Page) => {
			if (path === 'api') {
				await expect(main(page).getByText(/Programs can use \d+ addresses/)).toBeVisible();
			} else {
				await expect(main(page).getByText(/^Loading(?: .+)?$/)).toHaveCount(0);
			}
		}
	}))

];

// visit opens a page and waits until its content and the fonts are there.
export async function visit(page: Page, destination: Destination) {
	await page.goto(destination.path());
	const wideIndex = destination.path() === '/settings' && await page.evaluate(() => matchMedia('(min-width: 62.5em)').matches);
	await expect(main(page).getByRole('heading', { name: wideIndex ? 'Account' : destination.heading(), exact: true, level: 1 })).toBeVisible();
	await expect(main(page).getByRole('heading', { level: 1 })).toHaveCount(1);
	await destination.ready(page);
	// Font metrics can change the width after the words first appear.
	await page.evaluate(async () => { await document.fonts.ready; });
}
