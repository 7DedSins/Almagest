import type { BookSummary, Library, ShelfPage } from '../../src/lib/api/types';
import { expect, sideways, signIn, test, useServer } from './fixtures';

let token: string;

useServer(async (server) => {
	server.books('Seed', 60);
	server.copy('Seed', 'Novels/Cedar Reach/North');
	token = await server.ready('Novels');
});

test('home opens the newest book and the first live snapshot waits before refreshing it', async ({ page, server }) => {
	const requests: number[] = [];
	let homeAsked = () => {};
	const firstHome = new Promise<void>((resolve) => { homeAsked = resolve; });

	// Hold the stream like a buffering proxy. Home must ask while the stream is still held.
	await page.route('**/api/v1/events', async (route) => {
		await firstHome;
		await route.continue();
	});
	page.on('request', (request) => {
		const url = new URL(request.url());

		if (url.pathname === '/api/v1/home') {
			requests.push(Date.now());
			homeAsked();
		}
	});
	const home = (await server.ask('GET', '/home', undefined, token)).data;
	const newest: BookSummary = home.newest[0];
	await signIn(page, server.owner);
	const main = page.getByRole('main');
	await expect(main.getByRole('heading', { level: 1, name: newest.title })).toBeVisible();
	await expect(main.getByText('New in your library')).toBeVisible();
	await expect(main.getByText('You are reading')).toHaveCount(0);
	await expect(main.locator('.orbit circle[pathLength]')).toHaveCount(0);
	await expect(main.getByRole('link', { name: 'Open the book' })).toHaveAttribute('href', '/book/' + newest.id);
	await expect(main.getByRole('region', { name: 'New series' }).getByRole('listitem').first()).toBeVisible();
	expect(requests.length).toBeGreaterThan(0);
	const firstRequest = requests[0];
	await expect.poll(() => requests.length, { timeout: 10_000 }).toBeGreaterThan(1);
	expect(requests.filter((time) => time - firstRequest < 3000)).toHaveLength(1);
});

test('home uses saved progress and joins just the other books in a constellation', async ({ page, server, browserName }) => {
	const home = (await server.ask('GET', '/home', undefined, token)).data;
	const books: BookSummary[] = home.newest.slice(0, 8);
	const libraries: Library[] = home.libraries;
	await page.route('**/api/v1/home', (route) => route.fulfill({
		json: { ...home, libraries: libraries.map((library) => ({ ...library, unread: 3 })), continue: books.map((book, i) => ({
			book, editionId: null, totalProgression: (43 + i) / 100
		})) }
	}));
	await page.setViewportSize({ width: 320, height: 800 });
	await signIn(page, server.owner);
	const main = page.getByRole('main');
	await expect(main.getByRole('heading', { level: 1, name: books[0].title })).toBeVisible();
	await expect(main.getByText('You are reading')).toBeVisible();
	await expect(main.getByText('43% read', { exact: true })).toBeVisible();
	await expect(main.locator('.orbit circle[pathLength]')).toHaveAttribute('stroke-dasharray', '43 100');
	const total = libraries.reduce((sum, library) => sum + library.books, 0);
	await expect(main.getByText(total + ' of ' + (total + 3 * libraries.length) + ' books read')).toBeVisible();
	const row = main.getByRole('region', { name: 'Continue reading' });
	await expect(row.getByRole('listitem')).toHaveCount(7);
	await expect(row.locator('[data-constellation-star]')).toHaveCount(6);
	await expect(row.getByRole('progressbar')).toHaveCount(7);
	expect(await sideways(page)).toBe(0);

	const list = row.getByRole('list');
	const earlier = row.getByRole('button', { name: 'Earlier books in Continue reading' });
	const more = row.getByRole('button', { name: 'More books in Continue reading' });
	await expect(earlier).toBeDisabled();
	await more.click();
	await expect.poll(() => list.evaluate((element) => element.scrollLeft)).toBeGreaterThan(0);
	await earlier.click();
	await expect(earlier).toBeDisabled();

	const links = row.getByRole('link');
	await links.first().focus();
	await expect(links.first()).toBeFocused();

	for (let i = 1; i < books.length - 1; i++) {
		if (browserName === 'webkit') {
			// WebKit can skip links in its default Tab order.
			await links.nth(i).focus();
		} else {
			await page.keyboard.press('Tab');
		}

		await expect(links.nth(i)).toBeFocused();
	}

	await expect.poll(() => row.getByRole('list').evaluate((element) => element.scrollLeft)).toBeGreaterThan(0);
});

test('home waits until a shelf row is near before asking for it', async ({ page, server }) => {
	const root: ShelfPage = (await server.ask('GET', '/shelf?view=folders&limit=60', undefined, token)).data;
	const shelf = root.items.find(({ folder }) => folder && folder.folders > 0);

	if (!shelf?.folder) throw new Error('The library needs a shelf with subfolders.');

	const folders = ['Hazel', 'Alder', 'Willow', 'Cedar'].map((tree, i) => ({
		...shelf, id: 'shelf-' + i, folder: { ...shelf.folder!, id: 'shelf-' + i, name: tree + ' Reach' }
	}));
	const seen: string[] = [];
	await page.route('**/api/v1/shelf?*', async (route) => {
		const query = new URL(route.request().url()).searchParams;
		const id = query.get('folder');

		if (query.get('view') === 'folders' && !id && query.get('limit') === '60') {
			await route.fulfill({ json: { ...root, items: folders } });
		} else if (id?.startsWith('shelf-')) {
			seen.push(id);
			expect(query.get('limit')).toBe('12');
			await route.fulfill({ json: { ...root, items: [shelf] } });
		} else {
			await route.continue();
		}
	});
	await page.setViewportSize({ width: 375, height: 720 });
	await signIn(page, server.owner);
	const fourth = page.getByRole('main').getByRole('heading', { name: 'Cedar Reach', exact: true });
	await expect(fourth).toBeAttached();
	expect(seen).not.toContain('shelf-3');
	await fourth.scrollIntoViewIfNeeded();
	await expect.poll(() => seen).toContain('shelf-3');
});

test('a shelf opens and returns to its place, with the same shelf in the wide menu', async ({ page, server }) => {
	await page.setViewportSize({ width: 1280, height: 800 });
	await signIn(page, server.owner);
	await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Library', exact: true }).click();
	const main = page.getByRole('main');
	const shelf = main.getByRole('list', { name: 'Shelves' }).getByRole('link', { name: /^Cedar Reach/ });
	await expect(shelf).toBeInViewport();
	const address = await shelf.getAttribute('href');
	await expect(page.getByRole('navigation', { name: 'Main' }).getByRole('list', { name: 'Shelves' })
		.getByRole('link', { name: /^Cedar Reach/ })).toBeVisible();
	await shelf.click();
	await expect(page).toHaveURL(server.url + address);
	await expect(main.getByRole('heading', { level: 1, name: 'Cedar Reach' })).toBeVisible();
	await expect(main.getByRole('link', { name: 'Library', exact: true })).toBeVisible();
	await page.goBack();
	await expect(page).toHaveURL(server.url + '/books');
	await expect(shelf).toBeInViewport();
});

test('a series shows real volume numbers and preserves the full accessible title', async ({ page, server }) => {
	const result: ShelfPage = (await server.ask('GET', '/shelf?view=series&limit=1', undefined, token)).data;
	const group = result.items[0].series!;
	const [base] = result.items;
	const books = [
		{ ...base.book, title: group.name + ' 03 - The Tin Wall', series: [{ ...group, number: '3' }] },
		{ ...base.book, id: 'unnumbered', title: 'Copper Meadow', series: [{ ...group, number: '' }] }
	];
	await page.route('**/api/v1/books?*', async (route) => {
		if (new URL(route.request().url()).searchParams.get('series') === group.id) {
			await route.fulfill({ json: { items: books, next: null, sources: [] } });
			return;
		}

		await route.continue();
	});
	await signIn(page, server.owner);
	await page.goto('/series/' + encodeURIComponent(group.id));
	const main = page.getByRole('main');
	await expect(main.getByRole('heading', { level: 1, name: group.name, exact: true })).toBeVisible();
	const numbered = main.locator('a[href="/book/' + encodeURIComponent(books[0].id) + '"]');
	await expect(numbered).toHaveAccessibleName([books[0].title, books[0].authors.map(({ name }) => name).join(', ')].filter(Boolean).join(' '));
	await expect(numbered.locator('strong [aria-hidden="true"]')).toHaveText('The Tin Wall');
	await expect(numbered.getByText('3', { exact: true })).toBeVisible();
	const unnumbered = main.getByRole('link', { name: /^Copper Meadow/ });
	await expect(unnumbered).toBeVisible();
	await expect(unnumbered.getByText('Book 1', { exact: true })).toHaveCount(0);
	await expect(main.locator('.number')).toHaveCount(1);
	await expect(main.getByRole('progressbar')).toHaveCount(0);
});

test('search suggests series and authors before a query', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.goto('/search');
	const main = page.getByRole('main');
	await expect(main.getByRole('heading', { level: 1, name: 'Search' })).toBeVisible();
	await expect(main.getByRole('link', { name: 'Authors', exact: true })).toHaveAttribute('href', '/authors');
	await expect(main.getByRole('region', { name: 'New series' }).getByRole('link').first()).toHaveAttribute('href', /^\/series\//);
});

test('the sky stops when hidden, draws once with reduced motion, and draws nothing on Paper', async ({ page, server }) => {
	await page.addInitScript(() => {
		const original = CanvasRenderingContext2D.prototype.clearRect;
		CanvasRenderingContext2D.prototype.clearRect = function (...args) {
			const previous = Number(this.canvas.dataset.paints ?? 0);
			this.canvas.dataset.paints = String(previous + 1);
			original.apply(this, args);
		};
	});
	await signIn(page, server.owner);
	const canvas = page.locator('canvas[aria-hidden="true"]');
	const paints = async () => Number(await canvas.getAttribute('data-paints') ?? 0);
	const frames = () => page.evaluate(() => new Promise<void>((resolve) => {
		let count = 0;
		function next() {
			if (++count === 15) resolve();
			else requestAnimationFrame(next);
		}
		requestAnimationFrame(next);
	}));

	await expect.poll(paints).toBeGreaterThan(1);
	await page.evaluate(() => {
		Object.defineProperty(document, 'hidden', { value: true, configurable: true });
		document.dispatchEvent(new Event('visibilitychange'));
	});
	const hidden = await paints();
	await frames();
	expect(await paints()).toBe(hidden);

	await page.emulateMedia({ reducedMotion: 'reduce' });
	await page.evaluate(() => {
		Reflect.deleteProperty(document, 'hidden');
		document.dispatchEvent(new Event('visibilitychange'));
	});
	const still = await paints();
	expect(still).toBe(hidden + 1);
	await frames();
	expect(await paints()).toBe(still);
	await page.setViewportSize({ width: 375, height: 800 });
	await expect.poll(paints).toBe(still + 1);

	await page.evaluate(() => (document.documentElement.dataset.theme = 'parchment'));
	await expect(canvas).toBeHidden();
	const paper = await paints();
	await page.emulateMedia({ reducedMotion: 'no-preference' });
	await frames();
	expect(await paints()).toBe(paper);
});
