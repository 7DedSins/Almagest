import { checkAccess, expect, sideways, signIn, test, useServer } from './fixtures';

useServer(async (server) => {
	server.books('Novels', 60);
	server.books('Science', 20);
	await server.ready('Novels');
});

test('the owner adds, renames, removes and brings back a library', async ({ page, server }) => {
	await signIn(page, server.owner);
	await page.goto('/settings/libraries');
	const card = (name: string) => page.getByRole('region', { name, exact: true });
	await expect(card('Novels')).toContainText('60 books');
	expect(await checkAccess(page)).toEqual([]);

	await test.step('add', async () => {
		await page.getByRole('button', { name: 'Add a library' }).click();
		await page.getByRole('button', { name: 'Science', exact: true }).click();
		await expect(page.getByLabel('Name of the library')).toHaveValue('Science');
		await page.getByRole('button', { name: 'Use this folder' }).click();
		await expect(card('Science')).toContainText('20 books', { timeout: 30_000 });
	});

	await test.step('the same folder cannot be used twice', async () => {
		await page.getByRole('button', { name: 'Add a library' }).click();
		await page.getByRole('button', { name: 'Science', exact: true }).click();
		await expect(page.getByLabel('Name of the library')).toHaveValue('Science');
		await page.getByRole('button', { name: 'Use this folder' }).click();
		await expect(page.getByRole('alert')).toContainText('already part of a library');
		await page.reload();
	});

	await test.step('rename', async () => {
		await card('Science').getByRole('button', { name: 'Rename' }).click();
		const field = card('Science').getByLabel('Name of the library');
		await expect(field).toBeFocused();
		await field.fill('Knowledge & more');
		await page.keyboard.press('Enter');
		await expect(card('Knowledge & more')).toBeVisible();
	});

	await test.step('remove, and bring back with the same folder', async () => {
		await card('Knowledge & more').getByRole('button', { name: 'Remove' }).click();
		await expect(page.getByRole('dialog')).toContainText('No file is deleted.');
		await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click();
		await expect(card('Knowledge & more')).toBeHidden();
		await page.getByRole('button', { name: 'Add a library' }).click();
		await page.getByRole('button', { name: 'Science', exact: true }).click();
		await expect(page.getByLabel('Name of the library')).toHaveValue('Science');
		await page.getByRole('button', { name: 'Use this folder' }).click();
		await expect(card('Science')).toContainText('20 books');
	});

	expect(await sideways(page)).toBe(0);
});

// The promise of Almagest: a disk that is off, or nearly empty, never empties the library by itself.
test('many lost files change nothing until a person says so', async ({ page, server }) => {
	const token = await server.token();
	server.books('Shrinking', 40);
	await server.ask('POST', '/libraries', { name: 'Shrinking', kind: 'EBOOK', path: server.library('Shrinking') }, token);
	await server.scan(token);
	server.lose('Shrinking', 4);
	await server.scan(token);

	await signIn(page, server.owner);
	await page.getByRole('main').getByRole('link', { name: /Shrinking/ }).click();
	await expect(page.getByRole('main')).toContainText('Many files of “Shrinking” were gone at the last scan, so nothing was changed.');
	await expect(page.getByRole('main')).toContainText('40 books');
	await page.getByRole('link', { name: 'Look at the storage' }).click();

	const card = page.getByRole('region', { name: 'Shrinking', exact: true });
	await expect(card).toContainText('36 files were gone at the last scan, so Almagest changed nothing.');
	expect(await checkAccess(page)).toEqual([]);
	await card.getByRole('button', { name: 'These files are really gone' }).click();
	await expect(page.getByRole('dialog')).toContainText('Are 36 files really gone?');
	await page.getByRole('dialog').getByRole('button', { name: 'These files are really gone' }).click();
	await expect(card).toContainText('Everything is fine', { timeout: 30_000 });
	await expect(card.getByRole('button', { name: 'These files are really gone' })).toBeHidden();
	// One scan is not enough to call a file missing, so all books are still there.
	await expect(card).toContainText('40 books');
	await page.goto('/settings/scans');
	await expect(page.getByRole('heading', { name: 'Last scans' })).toBeVisible();
	await expect(page.getByText('36 files were gone, so nothing was changed')).toBeVisible();
});
