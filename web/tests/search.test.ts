import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const mocked = vi.hoisted(() => ({ ask: vi.fn() }));

vi.mock('../src/lib/api/client', async (original) => ({
	...(await original<typeof import('../src/lib/api/client')>()),
	ask: mocked.ask
}));

import { Problem } from '../src/lib/api/client';
import { Search } from '../src/lib/books/search.svelte';

const answer = (title: string) => ({ books: [{ id: title, title }], authors: [], series: [], sources: [] });
let search: Search;

// Lets the timers run, and then everything that waits for an answer.
const pass = (ms: number) => vi.advanceTimersByTimeAsync(ms);
const asked = () => mocked.ask.mock.calls.map(([, request]) => request.body.text);

beforeEach(() => {
	vi.useFakeTimers();
	mocked.ask.mockReset().mockImplementation(async (_: string, { body }: { body: { text: string } }) => answer(body.text));
	search = new Search();
});

afterEach(() => vi.useRealTimers());

// Asking after every letter would be five questions for "orbit", and only the last one counts.
it('waits until the typing pauses', async () => {
	for (const text of ['o', 'or', 'orb', 'orbi', 'orbit']) {
		search.type(text);
		await pass(100);
	}

	expect(asked()).toEqual([]);
	await pass(200);
	expect(asked()).toEqual(['orbit']);
	expect(mocked.ask.mock.calls[0][0]).toBe('searchCatalog');
	expect(search.result?.books[0].title).toBe('orbit');
	expect(search.found).toBe('orbit');
});

it('asks at once when somebody presses Enter, and not a second time', async () => {
	search.type('orbit');
	await search.now();
	expect(asked()).toEqual(['orbit']);
	await pass(1000);
	expect(asked()).toEqual(['orbit']);
});

it('ignores spaces at the ends and asks nothing for an empty field', async () => {
	search.type('  orbit ');
	await pass(300);
	expect(asked()).toEqual(['orbit']);
	search.type('orbit  ');
	await pass(300);
	expect(asked()).toEqual(['orbit']);
	search.type('   ');
	expect(search.result).toBeUndefined();
	await pass(300);
	expect(asked()).toEqual(['orbit']);
});

it('shows only the answer to the newest words', async () => {
	let slow!: (value: unknown) => void;
	mocked.ask.mockImplementationOnce(() => new Promise((resolve) => (slow = resolve)));
	search.type('old');
	await pass(300);
	expect(mocked.ask.mock.calls[0][2].aborted).toBe(false);
	search.type('new');
	await pass(300);
	expect(mocked.ask.mock.calls[0][2].aborted).toBe(true);
	slow(answer('old'));
	await pass(0);
	expect(search.result?.books[0].title).toBe('new');
});

// While somebody types on, the old results stay. An empty page after each letter would flicker.
it('keeps the results until the next ones are there', async () => {
	search.type('orbit');
	await pass(300);
	search.type('orbits');
	expect(search.result?.books[0].title).toBe('orbit');
	expect(search.found).toBe('orbit');
	await pass(300);
	expect(search.found).toBe('orbits');
});

it('says when it did not work, and can ask again', async () => {
	mocked.ask.mockRejectedValueOnce(new Problem('no-answer', 0, ''));
	search.type('orbit');
	await pass(300);
	expect(search.problem?.kind).toBe('no-answer');
	await search.now();
	expect(search.problem).toBeUndefined();
	expect(search.result?.books).toHaveLength(1);
});

it('asks again for the same words when the library has changed', async () => {
	search.type('orbit');
	await pass(300);
	await search.again();
	expect(asked()).toEqual(['orbit', 'orbit']);
	search.type('');
	await search.again();
	expect(asked()).toHaveLength(2);
});

it('forgets everything after a sign-out', async () => {
	search.type('orbit');
	await pass(300);
	search.type('secret');
	search.forget();
	await pass(1000);
	expect(search).toMatchObject({ text: '', result: undefined, found: '' });
	expect(asked()).toEqual(['orbit']);
});
