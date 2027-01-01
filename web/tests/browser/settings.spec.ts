import { expect, signIn, test, useServer } from './fixtures';

useServer(async (server) => {
	server.books('Novels', 12);
	await server.ready('Novels');
});

test('the list is the phone settings page and each page has a way back', async ({ page, server }) => {
	await page.setViewportSize({ width: 320, height: 720 });
	await signIn(page, server.owner);
	await page.goto('/settings');
	const main = page.getByRole('main');
	const settings = main.getByRole('navigation', { name: 'Settings' });
	await expect(main.getByRole('heading', { level: 1 })).toHaveText('Settings');
	await expect(main.getByRole('button', { name: 'Sign out' })).toBeHidden();
	await settings.getByRole('link', { name: 'Appearance' }).click();
	await expect(main.getByRole('heading', { level: 1 })).toHaveText('Appearance');
	await expect(settings).toBeHidden();
	await main.getByRole('link', { name: 'Settings', exact: true }).click();
	await expect(settings).toBeVisible();
	await page.goto('/settings/readers');
	await expect(page).toHaveURL(/\/settings\/people$/);
});

test('a key works until it is renewed, and each secret is shown once', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.goto('/settings/keys');
	await page.getByRole('button', { name: 'New key' }).click();
	await page.getByLabel('Name', { exact: true }).fill('Shelf program');
	await page.getByRole('checkbox', { name: /^Look/ }).check();
	await expect(page.getByLabel('End', { exact: true })).toHaveValue('365');
	await page.getByRole('button', { name: 'Make key' }).click();
	const secret = page.getByLabel('API key for Shelf program');
	await expect(secret).toHaveText(/^alm_key_[A-Z2-7]+$/);
	const oldKey = (await secret.textContent()) ?? '';
	await page.getByRole('button', { name: 'I have it' }).click();
	await expect(secret).toHaveCount(0);
	expect((await server.ask('GET', '/books', undefined, oldKey)).status).toBe(200);
	await page.getByRole('button', { name: 'Renew Shelf program' }).click();
	const confirm = page.getByRole('dialog');
	await expect(confirm).toContainText('The old key stops at once.');
	await confirm.getByRole('button', { name: 'Renew' }).click();
	await expect(secret).toHaveText(/^alm_key_[A-Z2-7]+$/);
	const newKey = (await secret.textContent()) ?? '';
	expect((await server.ask('GET', '/books', undefined, newKey)).status).toBe(200);
	expect((await server.ask('GET', '/books', undefined, oldKey)).status).toBe(401);
	await page.getByRole('button', { name: 'I have it' }).click();
	await expect(secret).toHaveCount(0);
	expect(await page.content()).not.toContain(newKey);
	expect(server.log()).not.toContain(newKey);
});

test('an expired key says when it ended', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.route('**/api/v1/credentials', async (route) => {
		await route.fulfill({ json: { items: [{
			id: 'old', kind: 'api_key', label: 'Old key', rights: ['look'], current: false,
			createdAt: '2026-10-01T12:00:00Z', expiresAt: '2026-12-30T12:00:00Z', lastUsedAt: null
		}] } });
	});
	await page.clock.setFixedTime(new Date('2027-01-01T12:00:00Z'));
	await page.goto('/settings/keys');
	await expect(page.getByText(/^Ended .*December 2026$/)).toBeVisible();
});

test('the owner finds a damaged file and searches the API reference', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.goto('/settings/problems');
	// The label lies over its radio, so a person clicks the label.
	await page.getByText(/^Damaged \(/).click();
	// This book has no cover and no author either, so its path stands there three times until the shorter list has come.
	await expect(page.getByRole('heading', { name: 'No cover' })).toBeHidden();
	await expect(page.getByText('special/book-6.epub', { exact: true })).toBeVisible();
	await expect(page.getByText(/Replace the file and scan again\.$/)).toBeVisible();

	await page.goto('/settings/api');
	await page.getByLabel('Find', { exact: true }).fill('/api/v1/problems files');
	await expect(page.getByText('/api/v1/problems', { exact: true })).toBeVisible();
	const example = page.locator('pre');
	await expect(example).toHaveCount(1);
	await expect(example).toBeHidden();
	await page.locator('summary').click();
	await expect(example).toBeVisible();
	await expect(example).toContainText(server.url + '/api/v1/problems');
	await expect(example).toContainText('Authorization: Bearer alm_app_REPLACE_ME');
	await page.locator('label', { hasText: /^\s*Look\s*$/ }).click();
	await expect(page.getByText('No addresses match.')).toBeVisible();
});

test('the owner clears finished copies and makes a backup', async ({ page, server }) => {
	const token = await server.token();
	const books = await server.ask('GET', '/books', undefined, token);
	const book = await server.ask('GET', '/books/' + books.data.items.find((item: { title: string }) => item.title.startsWith('Beyond the Lantern River')).id, undefined, token);
	const file = book.data.editions[0].files[0].id;
	const download = await fetch(server.url + '/api/v1/files/' + file + '/download', { headers: { Authorization: 'Bearer ' + token } });
	expect(download.status).toBe(200);
	await download.arrayBuffer();
	await signIn(page, server.owner);
	await page.goto('/settings/storage');
	await page.getByRole('button', { name: 'Delete all copies' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Delete all copies' }).click();
	await expect(page.getByText(/^0 copies,/)).toBeVisible();

	await page.goto('/settings/backups');
	const made = page.waitForResponse((response) => response.url().endsWith('/api/v1/backups') && response.request().method() === 'POST');
	await page.getByRole('button', { name: 'Make a backup now' }).click();
	expect((await made).status()).toBe(201);
	await expect(page.getByRole('main').locator('time').first()).toBeVisible();
});

test('a browser library can use the series saved inside books', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.goto('/settings/libraries');
	const sort = page.getByRole('region', { name: 'Novels' }).getByLabel('Sort by');
	const patched = page.waitForResponse((response) => response.url().includes('/api/v1/libraries/') && response.request().method() === 'PATCH');
	await sort.selectOption('books');
	expect((await patched).status()).toBe(200);
	await page.reload();
	await expect(sort).toHaveValue('books');
});
