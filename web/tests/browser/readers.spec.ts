import { checkAccess, expect, signIn, test, useServer, watch } from './fixtures';

// The owner anna, and one library with books.
useServer(async (server) => {
	server.books('Novels', 30);
	await server.ready('Novels');
});

test('a reader gets an account, reads, is blocked, comes back, and is deleted', async ({ page, browser, server }) => {
	const bobs = await browser.newContext({ baseURL: server.url, reducedMotion: 'reduce' });
	const bad = watch(bobs, server);
	const bob = await bobs.newPage();
	await signIn(page, server.owner);
	await page.goto('/settings/readers');
	await expect(page.getByText('No other readers yet.')).toBeVisible();

	const password = await test.step('the owner makes the account and sees the password once', async () => {
		await page.getByLabel('User name').fill('bob smith');
		await page.getByRole('button', { name: 'Add reader' }).click();
		await expect(page.getByText('A user name can have letters')).toBeVisible();
		await page.getByLabel('User name').fill('Bob');
		await page.getByRole('button', { name: 'Add reader' }).click();
		const secret = page.getByLabel('The password of Bob');
		await expect(secret).toHaveText(/^[A-Z2-7]{5}(-[A-Z2-7]{5}){3}$/);
		expect(await checkAccess(page)).toEqual([]);
		const text = (await secret.textContent()) ?? '';
		await page.getByRole('button', { name: 'I have it' }).click();
		await expect(secret).toBeHidden();
		await page.reload();
		await expect(page.getByRole('listitem').filter({ hasText: 'Bob' })).toBeVisible();
		expect(await page.content()).not.toContain(text);
		expect(server.log()).not.toContain(text);

		return text;
	});

	await test.step('the reader sees the books, and nothing about the server', async () => {
		await signIn(bob, { username: 'bob', password });
		await expect(bob.getByText('30 books in 1 library')).toBeVisible();
		await bob.goto('/library/' + (await server.ask('GET', '/libraries', undefined, await server.token())).data.items[0].id);
		await expect(bob.getByRole('link', { name: 'Manage' })).toBeHidden();
		await bob.goto('/settings/readers');
		await expect(bob.getByText('There is nothing at this address.')).toBeVisible();
		await bob.goto('/settings/libraries');
		await expect(bob.getByText('There is nothing at this address.')).toBeVisible();
		await bob.goto('/settings');
		await expect(bob.getByRole('heading', { name: 'This server' })).toBeHidden();

		// What the page hides, the server refuses too. No answer names a folder.
		const token = await server.token({ username: 'bob', password });

		for (const [method, path, body] of [
			['GET', '/users'], ['POST', '/users', { username: 'x' }], ['GET', '/scans'], ['POST', '/scans', {}], ['DELETE', '/scans/running'],
			['POST', '/folders', { path: '' }], ['POST', '/libraries', { name: 'x', kind: 'EBOOK', path: '/' }], ['POST', '/credentials', { kind: 'scan_token', label: 'x' }]
		] as const) {
			expect((await server.ask(method, path, body, token)).status, `${method} ${path}`).toBe(403);
		}

		const { data } = await server.ask('GET', '/shelf', undefined, token);
		const book = await server.ask('GET', '/books/' + data.items[0].book.id, undefined, token);
		expect((await server.ask('PATCH', '/books/' + data.items[0].book.id, { series: null }, token)).status).toBe(403);
		expect(JSON.stringify([data, book.data])).not.toContain('"path"');
	});

	const own = 'my own long password';

	await test.step('the page asks for an own password, and changing it ends the hint', async () => {
		await expect(bob.getByText('Almagest made your password.')).toBeVisible();
		await bob.getByLabel('Old password').fill('wrong');
		await bob.getByLabel('New password', { exact: true }).fill(own);
		await bob.getByLabel('New password again').fill(own);
		await bob.getByRole('button', { name: 'Change password' }).click();
		await expect(bob.getByText('The old password is wrong.')).toBeVisible();
		await expect(bob.getByLabel('Old password')).toBeFocused();
		await bob.getByLabel('Old password').fill(password);
		await bob.getByRole('button', { name: 'Change password' }).click();
		await expect(bob.getByText('Your password is changed.')).toBeVisible();
		await expect(bob.getByText('Almagest made your password.')).toBeHidden();
		expect(await checkAccess(bob)).toEqual([]);
	});

	const row = page.getByRole('listitem').filter({ hasText: 'Bob' });

	await test.step('blocking signs the reader out everywhere, also in an open page', async () => {
		await row.getByRole('button', { name: 'Block' }).click();
		const question = page.getByRole('dialog');
		await expect(question).toContainText('All places in the books stay.');
		expect(await checkAccess(page)).toEqual([]);
		// Escape is "no". The harmless answer needs no aim.
		await page.keyboard.press('Escape');
		await expect(question).toBeHidden();
		await expect(row.getByText('Blocked')).toBeHidden();
		await row.getByRole('button', { name: 'Block' }).click();
		await question.getByRole('button', { name: 'Block' }).click();
		await expect(row.getByText('Blocked')).toBeVisible();
		await expect(bob.getByRole('button', { name: 'Sign in' })).toBeVisible({ timeout: 30_000 });
		await bob.getByLabel('User name').fill('bob');
		await bob.getByLabel('Password', { exact: true }).fill(own);
		await bob.getByRole('button', { name: 'Sign in' }).click();
		// The same words as for a wrong password, so nobody finds out that the account exists.
		await expect(bob.getByRole('alert')).toContainText('The user name or the password is wrong.');
	});

	await test.step('letting in again needs a new sign-in, and the old password still works', async () => {
		await row.getByRole('button', { name: 'Let in again' }).click();
		await expect(row.getByText('Blocked')).toBeHidden();
		await signIn(bob, { username: 'bob', password: own });
	});

	await test.step('only a blocked account can be deleted', async () => {
		await expect(row.getByRole('button', { name: 'Delete for ever' })).toBeHidden();
		await row.getByRole('button', { name: 'Block' }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Block' }).click();
		await row.getByRole('button', { name: 'Delete for ever' }).click();
		await expect(page.getByRole('dialog')).toContainText('It cannot be undone.');
		await page.getByRole('dialog').getByRole('button', { name: 'Delete for ever' }).click();
		await expect(page.getByText('No other readers yet.')).toBeVisible();
	});

	expect(bad).toEqual([]);
	await bobs.close();
});

test('the owner ends a device, and makes a token for scans', async ({ page, server }) => {
	const phone = await server.ask('POST', '/auth/token', { ...server.owner, label: '<b>Old phone</b>' });
	await signIn(page, server.owner);
	await page.goto('/settings');
	const row = page.getByRole('listitem').filter({ hasText: '<b>Old phone</b>' });
	await row.getByRole('button', { name: 'End <b>Old phone</b>' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'End' }).click();
	await expect(row).toBeHidden();
	expect((await server.ask('GET', '/home', undefined, phone.data.token)).status).toBe(401);

	await page.getByRole('form', { name: 'Make a scan token' }).getByLabel('Name', { exact: true }).fill('uploads');
	await page.getByRole('button', { name: 'Make a token' }).click();
	const token = (await page.getByLabel('Scan token for uploads').textContent()) ?? '';
	expect(token).toMatch(/^alm_scan_/);
	expect((await server.ask('GET', '/home', undefined, token)).status).toBe(403);
	expect((await server.ask('POST', '/scans', {}, token)).status).toBe(202);
	expect(server.log()).not.toContain(token);
	await page.getByRole('button', { name: 'I have it' }).click();
	await expect(page.getByRole('listitem').filter({ hasText: 'uploads' })).toContainText('Scan token');
});

test('a person makes an app password, and an e-reader app opens the catalog with it', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.goto('/settings');
	// The tests use plain HTTP, so the page warns.
	await expect(page.getByText('This page has no HTTPS.', { exact: false })).toBeVisible();
	await page.getByRole('form', { name: 'Use an e-reader app' }).getByLabel('Name', { exact: true }).fill('my e-reader');
	await page.getByRole('button', { name: 'Make an app password' }).click();
	const password = (await page.getByLabel('App password for my e-reader').textContent()) ?? '';
	expect(password).toMatch(/^[a-z2-9]{4}(-[a-z2-9]{4}){3}$/);
	await expect(page.getByText(server.url + '/opds/v1.2/catalog')).toBeVisible();
	const open = (secret: string) => fetch(server.url + '/opds/v1.2/catalog', { headers: { Authorization: 'Basic ' + Buffer.from(`${server.owner.username}:${secret}`).toString('base64') } });
	const answer = await open(password);
	expect(answer.status).toBe(200);
	expect(await answer.text()).toContain('Recently added');
	expect(server.log()).not.toContain(password);
	await page.getByRole('button', { name: 'I have it' }).click();
	const row = page.getByRole('listitem').filter({ hasText: 'my e-reader' });
	await expect(row).toContainText('App password');
	await row.getByRole('button', { name: 'End my e-reader' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'End' }).click();
	await expect(row).toBeHidden();
	expect((await open(password)).status).toBe(401);
});
