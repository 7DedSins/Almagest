import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { expect, test as base, type BrowserContext, type Frame, type Page } from '@playwright/test';
import { Almagest } from './server';

export { expect };

// The accessibility checker as one long script. evaluate runs it in the page, so the page policy does not have to allow it.
const axe = readFileSync(createRequire(import.meta.url).resolve('axe-core/axe.min.js'), 'utf8');

// Some virus scanners put a script of their own into every page without HTTPS. On such a computer, TEST_SCANNER is the end of its address.
// GitHub has none, so there every other address is a mistake.
const scanner = process.env.TEST_SCANNER;

// watch notes everything that must never happen, on any page and in any test. Look at the list before a window is closed: Playwright then takes
// a picture with a style of its own, and WebKit calls that a break of the page policy. After a test that is red already, such a line means nothing.
export function watch(context: BrowserContext, server: Almagest): string[] {
	const bad: string[] = [];

	context.on('request', (request) => {
		const url = new URL(request.url());

		if (!['data:', 'blob:'].includes(url.protocol) && url.origin !== server.url && !(scanner && url.hostname.endsWith(scanner))) {
			bad.push('a request to another website: ' + request.url());
		}
	});
	context.on('console', (message) => {
		// "Refused to load ..." and "Content-Security-Policy: ..." are the words of the browsers when the page breaks its own policy.
		if (/content.security.policy|refused to/i.test(message.text()) && !(scanner && message.text().includes(scanner))) {
			bad.push(`the page policy on ${message.page()?.url()}, ${message.location().url}: ${message.text()}`);
		}
	});
	context.on('weberror', (error) => bad.push('a mistake in a script: ' + error.error().message));

	return bad;
}

// The server of the file that runs now. Playwright runs one file at a time in each of its processes.
let current: Almagest | undefined;

// test gives each test a page that is watched, and the server of its file.
export const test = base.extend<{ server: Almagest }>({
	server: async ({}, use) => {
		if (!current) {
			throw new Error('call useServer at the top of the file');
		}

		await use(current);
	},
	// Playwright reads this before the server has started too, and then it is undefined.
	baseURL: async ({}, use) => use(current?.url),
	context: async ({ context, server }, use) => {
		const bad = watch(context, server);
		await use(context);
		expect(bad).toEqual([]);
	}
});

// useServer starts one server for all tests of a file, because starting and scanning takes seconds. prepare makes books and accounts.
export function useServer(prepare: (server: Almagest) => Promise<void> | void = () => {}): void {
	test.beforeAll(async () => {
		current = await Almagest.start();
		await prepare(current);
	});

	test.afterAll(async () => {
		// Without a server, the reason stands in the mistake of beforeAll.
		if (!current) {
			return;
		}

		const server = current;
		current = undefined;
		await server.stop();
		// Checked after every file, whatever its tests were about.
		expect(server.log()).not.toContain(server.owner.password);
	});
}

// signIn uses the form, like a person.
export async function signIn(page: Page, user: { username: string; password: string }): Promise<void> {
	await page.goto('/');
	await page.getByLabel('User name').fill(user.username);
	await page.getByLabel('Password', { exact: true }).fill(user.password);
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
}

// checkAccess runs axe-core and gives one line for each thing that shuts somebody out, such as a field without a name.
export async function checkAccess(page: Page): Promise<string[]> {
	await page.evaluate(axe);

	return page.evaluate(async () => {
		const { violations } = await (globalThis as any).axe.run(document, { runOnly: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'] });

		return violations.flatMap((rule: any) => rule.nodes.map((node: any) => `${rule.id}: ${node.target.join(' ')} (${rule.help})`));
	});
}

// sideways is how many pixels the page is wider than the window. 0 is the only good answer.
export const sideways = (page: Page): Promise<number> => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

export async function chapter(page: Page): Promise<Frame> {
	let frame: Frame | undefined;
	await expect.poll(() => {
		frame = page.frames().find((item) => item.url().startsWith('blob:'));
		return !!frame;
	}).toBe(true);
	return frame!;
}

// seen waits until the words are in the book. A chapter that is being changed takes its frame away, so a try can fail.
export async function seen(page: Page, words: RegExp | string, inView = false): Promise<void> {
	await expect(async () => {
		const text = (await chapter(page)).getByText(words);
		if (inView) await expect(text).toBeInViewport({ timeout: 500 });
		else await expect(text).toHaveCount(1, { timeout: 500 });
	}).toPass();
}
