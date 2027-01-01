import type { BrowserContext, Page } from '@playwright/test';
import type { Book, BookPage, BookParts } from '../../src/lib/api/types';
import { expect, signIn, test, useServer, watch } from './fixtures';

let readerPath: string;
let rawPath: string;

useServer(async (server) => {
	server.reading('Hostile', true);
	const token = await server.ready('Hostile');
	const books = (await server.ask('GET', '/books', undefined, token)).data as BookPage;
	const book = books.items.find(({ title }) => title === 'Hostile test');
	if (!book) throw new Error('The library needs the hostile test book.');
	readerPath = '/read/' + encodeURIComponent(book.id);
	const details = (await server.ask('GET', '/books/' + encodeURIComponent(book.id), undefined, token)).data as Book;
	const filePath = '/files/' + encodeURIComponent(details.editions[0].files[0].id);
	const copy = await server.ask('POST', filePath + '/copy', undefined, token);
	if (copy.data.state !== 'READY') {
		await expect.poll(async () => (await server.ask('GET', filePath + '/copy', undefined, token)).data.state).toBe('READY');
	}
	const index = (await server.ask('GET', filePath + '/parts', undefined, token)).data as BookParts;
	const number = index.parts.findIndex(({ name }) => name === 'OEBPS/chapter1.xhtml');
	expect(number).toBeGreaterThanOrEqual(0);
	rawPath = '/api/v1' + filePath + '/parts/' + index.version + '/' + number;
});

// A route sees only what really leaves the browser. The event "request" also comes for things that the policy has stopped.
async function outgoing(context: BrowserContext): Promise<string[]> {
	const requests: string[] = [];
	await context.route(({ hostname }) => hostname === 'evil.example', (route) => {
		requests.push(route.request().url());
		return route.abort();
	});
	// The chapter also has a picture with an address of this server.
	await context.route('**/api/v1/home', (route) => {
		if (route.request().resourceType() !== 'fetch') requests.push(route.request().url());
		return route.continue();
	});
	return requests;
}

async function assertSafe(page: Page, requests: string[]): Promise<void> {
	await expect(async () => {
		const frame = page.frames().find((item) => item.url().startsWith('blob:'))!;
		await expect(frame.getByText('These words should still be here.')).toHaveCount(1, { timeout: 500 });
	}).toPass();
	expect(await page.evaluate(() => Reflect.get(window, 'almagestAttacked'))).toBeUndefined();
	expect(requests).toEqual([]);
	expect(new URL(page.url()).pathname).toBe(readerPath);
}

test('the reader keeps hostile content inert', async ({ page, context, server }) => {
	await signIn(page, server.owner);
	const requests = await outgoing(context);
	await page.goto(readerPath);
	await assertSafe(page, requests);
});

test('cleaning alone keeps hostile content inert', async ({ page, context, server }) => {
	await signIn(page, server.owner);
	const requests = await outgoing(context);
	await page.route('**/read/**', async (route) => {
		const response = await route.fetch();
		const headers = response.headers();
		delete headers['content-security-policy'];
		await route.fulfill({ response, headers });
	});
	await page.goto(readerPath);
	await assertSafe(page, requests);
});

test('the reader policy and engine sandbox block the raw chapter', async ({ browser, server }) => {
	const context = await browser.newContext({ baseURL: server.url });
	const bad = watch(context, server);
	const page = await context.newPage();
	await signIn(page, server.owner);
	const requests = await outgoing(context);
	await page.goto(readerPath);
	await expect(page.getByRole('button', { name: 'Contents', exact: true })).toBeVisible();
	const rawResponse = await page.request.get(rawPath);
	expect(rawResponse.ok()).toBe(true);
	const raw = await rawResponse.text();

	await page.evaluate(({ raw, origin }) => {
		const frame = document.createElement('iframe');
		frame.title = 'Raw hostile chapter';
		// The weaker form, as Safari gets it. So this test is about the policy and not about the frame.
		frame.setAttribute('sandbox', 'allow-same-origin allow-scripts');
		const text = raw.replace('src="/api/v1/home"', 'src="' + origin + '/api/v1/home"');
		const url = URL.createObjectURL(new Blob([text], { type: 'application/xhtml+xml' }));
		frame.addEventListener('load', () => URL.revokeObjectURL(url), { once: true });
		frame.src = url;
		document.body.append(frame);
	}, { raw, origin: server.url });

	await expect(page.frameLocator('iframe[title="Raw hostile chapter"]').getByText('These words should still be here.')).toBeAttached();
	await assertSafe(page, requests);
	// These are the resources and inline actions deliberately refused by this fixture.
	const attempted = /evil\.example\/(?:refresh|preload|sheet\.css|attack\.js|import\.css|font\.woff2|picture|density|frame|object|embed|form|srcset|svg|set|poster|movie)|\/api\/v1\/home|(?:inline|script-src-attr|about:srcdoc|base-uri)/i;
	// The browsers tell about a request before the policy stops it. assertSafe has seen that none of them left.
	expect(bad.filter((line) => !/^(?:the page policy on |a request to another website: https:\/\/evil\.example\/)/.test(line) || !attempted.test(line))).toEqual([]);
	await context.close();
});

test('the closed frame alone runs no script of the raw chapter', async ({ browser, server, browserName }) => {
	// Safari needs scripts to be allowed in the frame, see foliate/sandbox.js. There the other two walls must hold.
	test.skip(browserName === 'webkit');
	// A context of its own: pictures and styles are really asked for here, and the shared one calls that a mistake.
	const context = await browser.newContext({ baseURL: server.url });
	const page = await context.newPage();
	await signIn(page, server.owner);
	await outgoing(context);
	await page.route('**/read/**', async (route) => {
		const response = await route.fetch();
		const headers = response.headers();
		delete headers['content-security-policy'];
		await route.fulfill({ response, headers });
	});
	await page.goto(readerPath);
	await expect(page.getByRole('button', { name: 'Contents', exact: true })).toBeVisible();
	const raw = await (await page.request.get(rawPath)).text();
	const sandbox = await (await page.frames().find((frame) => frame.url().startsWith('blob:'))!.frameElement()).getAttribute('sandbox');
	expect(sandbox).toBe('allow-same-origin');

	await page.evaluate(({ raw, sandbox }) => {
		const frame = document.createElement('iframe');
		frame.title = 'Raw hostile chapter';
		frame.setAttribute('sandbox', sandbox!);
		// Without the jump to another page, because the words must stay there to be seen.
		frame.src = URL.createObjectURL(new Blob([raw.replace(/<meta http-equiv[^>]*>/, '')], { type: 'application/xhtml+xml' }));
		document.body.append(frame);
	}, { raw, sandbox });

	await expect(page.frameLocator('iframe[title="Raw hostile chapter"]').getByText('These words should still be here.')).toBeAttached();
	await page.waitForTimeout(500);
	expect(await page.evaluate(() => Reflect.get(window, 'almagestAttacked'))).toBeUndefined();
	await context.close();
});
