import { checkAccess, expect, sideways, test, useServer } from './fixtures';

// A new container: no account, no library, and not even a folder with books.
useServer();

test('a new owner gets to the books with the keyboard only', async ({ page, server }) => {
	const press = (...keys: string[]) => keys.reduce((before, key) => before.then(() => page.keyboard.press(key)), Promise.resolve());
	const focused = page.locator(':focus');

	// Somebody opens an address inside the app before there is an account. The page asks for the first account, and the address stays.
	await page.goto('/settings');
	await expect(page.getByRole('heading', { name: 'Almagest' })).toBeVisible();
	await expect(page).toHaveTitle('Almagest');
	await expect(page.getByText('Make your account. It owns this library.')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Go on' })).toBeVisible();
	await expect(page.getByRole('img', { name: 'Step 1 of 2' })).toBeVisible();
	expect(await checkAccess(page)).toEqual([]);

	await test.step('mistakes are shown at their field', async () => {
		await page.getByLabel('User name').focus();
		await page.keyboard.type('not a name');
		await press('Tab');
		await expect(focused).toHaveAccessibleName('Email');
		await press('Tab');
		await page.keyboard.type(server.owner.password);
		// The first Tab stops at the button that shows the password.
		await press('Tab');
		await expect(focused).toHaveAccessibleName('Show password');
		await press('Tab');
		await page.keyboard.type('something else');
		await press('Enter');
		await expect(page.getByText('The two passwords are not the same.')).toBeVisible();
		await expect(focused).toHaveAccessibleName('Password again');
		await press('ControlOrMeta+a');
		await page.keyboard.type(server.owner.password);
		await press('Enter');
		await expect(page.getByText('A user name can have letters from a to z')).toBeVisible();
		await expect(focused).toHaveAccessibleName('User name');
	});

	await test.step('a good name makes the account and signs in, without an email', async () => {
		await press('ControlOrMeta+a');
		await page.keyboard.type(server.owner.username);
		await press('Enter');
		await expect(page).toHaveTitle('Settings - Almagest');
		expect(new URL(page.url()).pathname + new URL(page.url()).search).toBe('/settings');
	});

	await test.step('without a folder, the page says what is missing', async () => {
		await page.getByRole('link', { name: 'Home' }).focus();
		await press('Enter');
		await expect(page.getByText('- /path/to/your/books:/library:ro')).toBeVisible();
		await expect(page.getByRole('heading', { name: 'Where are your books?' })).toBeVisible();
		await expect(page.getByText('Almagest only reads this folder. It never changes it.')).toBeVisible();
		await expect(page.getByRole('img', { name: 'Step 2 of 2' })).toBeVisible();
		expect(await checkAccess(page)).toEqual([]);
		server.books('Novels', 60);
		await page.getByRole('button', { name: 'Look again' }).focus();
		await press('Enter');
	});

	await test.step('a folder becomes a library, and its books appear', async () => {
		await page.getByRole('button', { name: 'Novels' }).focus();
		await press('Enter');
		await expect(page.getByLabel('Name of the library')).toHaveValue('Novels');
		expect(await checkAccess(page)).toEqual([]);
		await page.getByLabel('Name of the library').focus();
		await press('Enter');
		await expect(page.getByText('60 books in 1 library')).toBeVisible({ timeout: 30_000 });
		await page.getByRole('heading', { name: 'New series' }).scrollIntoViewIfNeeded();
		await expect(page.getByRole('main').getByRole('listitem').first()).toBeVisible();
		expect(await sideways(page)).toBe(0);
	});
});

test('a sign-in that fails says so, and nothing typed is left in the address', async ({ page, server }) => {
	await page.goto('/books?order=added');
	await expect(page.getByRole('button', { name: 'Sign in' })).toBeVisible();
	await expect(page).toHaveTitle('Almagest');
	await page.getByLabel('User name').fill(server.owner.username);
	await page.getByLabel('Password', { exact: true }).fill('not the password');
	await page.getByRole('button', { name: 'Sign in' }).click();
	await expect(page.getByRole('alert')).toContainText('The user name or the password is wrong.');
	await expect(page.getByLabel('Password', { exact: true })).toBeFocused();
	await expect(page.getByLabel('Password', { exact: true })).toHaveValue('');
	await page.getByLabel('Password', { exact: true }).fill(server.owner.password);
	await page.keyboard.press('Enter');
	await expect(page.getByRole('heading', { name: 'Library', exact: true })).toBeVisible();
	expect(new URL(page.url()).search).toBe('?order=added');
	// The cookie of the sign-in is invisible to scripts, and nothing about the person is saved in the browser.
	expect(await page.evaluate(() => document.cookie + JSON.stringify({ ...localStorage }))).toBe('{}');
	expect(server.log()).not.toContain('not the password');
});
