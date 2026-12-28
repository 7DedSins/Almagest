import { render } from 'svelte/server';
import { describe, expect, it, vi } from 'vitest';

// SvelteKit fills page.status in a real app. Here each test sets it, for example to 404.
// vi.hoisted runs before the imports, so the value exists when +error.svelte is loaded.
const mocked = vi.hoisted(() => ({ page: { status: 500 } }));

vi.mock('$app/state', () => ({ page: mocked.page }));

import ErrorPage from '../src/routes/+error.svelte';
import HomePage from '../src/routes/+page.svelte';

// Svelte adds its own class name to the link, so [^>]* accepts anything after the address.
const startLink = /<a href="\/"[^>]*>Go to the start page<\/a>/;

// "<title>Almagest</title>" gives "Almagest". A head without a title gives undefined.
function titleOf(head: string) {
	return head.match(/<title>(.*?)<\/title>/)?.[1];
}

describe('error page', () => {
	it('shows the not found message for 404', () => {
		mocked.page.status = 404;
		const { head, body } = render(ErrorPage);

		expect(body).toContain('There is nothing at this address.');
		expect(body).not.toContain('Something went wrong.');
		expect(titleOf(head)).toBe('Not found - Almagest');
		expect(body).toMatch(startLink);
	});

	// Only 404 may say that nothing is there. 403 means the page exists but is not allowed.
	it.each([500, 403])('shows the error message for status %i', (status) => {
		mocked.page.status = status;
		const { head, body } = render(ErrorPage);

		expect(body).toContain('Something went wrong.');
		expect(body).not.toContain('There is nothing at this address.');
		expect(titleOf(head)).toBe('Error - Almagest');
		expect(body).toMatch(startLink);
	});
});

it('shows the home page title and placeholder', () => {
	const { head, body } = render(HomePage);

	expect(titleOf(head)).toBe('Almagest');
	expect(body).toContain('The library is not on this page yet.');
});
