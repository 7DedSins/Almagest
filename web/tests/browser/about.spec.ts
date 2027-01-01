import { checkAccess, expect, signIn, test, useServer, watch } from './fixtures';

useServer(async (server) => {
	server.books('Novels', 1);
	await server.ready('Novels');
});

test('settings show the version to the owner, and the licences to everybody', async ({ page, browser, server }) => {
	await signIn(page, server.owner);
	await page.goto('/settings/about');
	const about = page.getByRole('main');
	// The program of this test is built without a version, so it calls itself "dev".
	await expect(about.getByText('Almagest, own build')).toBeVisible();
	expect(await checkAccess(page)).toEqual([]);

	// Every link leads to a text file with a licence, and not to the app or to an empty file.
	const links = await about.getByRole('list', { name: 'Licences' }).getByRole('link').evaluateAll((found) => found.map((link) => (link as HTMLAnchorElement).href));
	expect(links.map((link) => new URL(link).pathname).sort()).toEqual(
		['atkinson-hyperlegible', 'dm-sans', 'foliate-js', 'fraunces', 'literata', 'lucide', 'opendyslexic', 'server', 'web'].map((name) => `/licences/${name}.txt`));

	for (const link of links) {
		const answer = await fetch(link);
		expect(answer.headers.get('content-type'), link).toContain('text/plain');
		expect((await answer.text()).toLowerCase(), link).toMatch(/licen[cs]e|permission/);
	}

	// A click leaves the app for the file, without "There is nothing at this address." The window is not watched: a browser wants to add an icon
	// or a style of its own to a plain text, and the strict policy of the file refuses that.
	const other = await browser.newContext({ baseURL: server.url });
	const file = await other.newPage();
	await signIn(file, server.owner);
	await file.goto('/settings/about');
	await file.getByRole('link', { name: 'The server' }).click();
	await expect(file.getByText('The Go standard library')).toBeVisible();
	await other.close();

	const token = await server.token();
	const made = await server.ask('POST', '/users', { username: 'Bob' }, token);
	expect(made.status).toBe(201);
	const bobs = await browser.newContext({ baseURL: server.url });
	const bad = watch(bobs, server);
	const bob = await bobs.newPage();
	await signIn(bob, { username: 'Bob', password: made.data.password });
	await bob.goto('/settings/about');
	const his = bob.getByRole('main');
	await expect(his.getByRole('link', { name: 'The server' })).toBeVisible();
	await expect(his.getByText('own build')).toBeHidden();
	expect(bad).toEqual([]);
	await bobs.close();
});
