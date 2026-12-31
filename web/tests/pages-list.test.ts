import { beforeEach, describe, expect, it, vi } from 'vitest';
import { Problem } from '../src/lib/api/client';
import { keepPages, forgetPages, Pages } from '../src/lib/api/pages.svelte';

type Item = { id: string; word: string };

// The list on the server. Each test changes it as it likes.
let server: Item[];
const asked = vi.fn();
const source = { id: 's', libraryId: 'l', state: 'OK', lastGoodScanAt: null } as const;

async function question({ after, limit }: { after?: string; limit: number }) {
	asked(after, limit);
	const begin = after === undefined ? 0 : server.findIndex(({ id }) => id === after) + 1;

	if (after !== undefined && begin === 0) {
		throw new Problem('bad-cursor', 400, '');
	}

	const items = server.slice(begin, begin + limit);

	return { items, next: begin + limit < server.length ? items[items.length - 1].id : null, sources: [source] };
}

const make = (size = 3) => new Pages<Item>(question, size);
const words = (pages: Pages<Item>) => pages.items.map(({ word }) => word).join('');
const letters = (text: string): Item[] => [...text].map((word) => ({ id: word.toLowerCase(), word }));

beforeEach(() => {
	server = letters('abcdefgh');
	asked.mockClear();
	forgetPages();
});

describe('reading on', () => {
	it('adds page after page until the end', async () => {
		const pages = make();
		expect(pages).toMatchObject({ started: false, ended: false });
		await pages.more();
		expect(words(pages)).toBe('abc');
		expect(pages).toMatchObject({ started: true, ended: false });
		expect(pages.sources).toEqual([source]);
		await pages.more();
		await pages.more();
		expect(words(pages)).toBe('abcdefgh');
		expect(pages.ended).toBe(true);
		asked.mockClear();
		await pages.more();
		expect(asked).not.toHaveBeenCalled();
	});

	// The end of the page and the button can both ask at the same moment.
	it('asks only once for the same page', async () => {
		const pages = make();
		await Promise.all([pages.more(), pages.more()]);
		expect(asked).toHaveBeenCalledTimes(1);
		expect(words(pages)).toBe('abc');
	});

	it('shows no item twice when the server moves it', async () => {
		const pages = make();
		await pages.more();
		server = letters('abcaxyz');
		server[3].id = 'a';
		await pages.more();
		expect(words(pages)).toBe('abcxy');
	});

	it('keeps what it has when a page does not come, and can try again', async () => {
		let works = true;
		const pages = new Pages<Item>((request) => (works ? question(request) : Promise.reject(new Problem('no-answer', 0, ''))), 3);
		await pages.more();
		works = false;
		await pages.more();
		expect(words(pages)).toBe('abc');
		expect(pages).toMatchObject({ ended: false, busy: false });
		expect(pages.problem?.kind).toBe('no-answer');
		works = true;
		await pages.more();
		expect(words(pages)).toBe('abcdef');
		expect(pages.problem).toBeUndefined();
	});

	it('says why a page did not come', async () => {
		const pages = new Pages<Item>(async () => {
			throw new Problem('no-answer', 0, '');
		}, 3);
		await pages.more();
		expect(pages.problem?.kind).toBe('no-answer');
		expect(pages).toMatchObject({ busy: false, started: false, ended: false });
	});
});

describe('asking again', () => {
	it('shows new items without losing the place', async () => {
		const pages = make();
		await pages.more();
		await pages.more();
		server = letters('aBbcdefgh').map((item, i) => ({ ...item, id: 'n' + i + item.word }));
		await pages.again();
		// Six items were there, so at least six are there again. A person who scrolled down stays where they are.
		expect(words(pages).startsWith('aBbcde')).toBe(true);
		expect(pages.ended).toBe(false);
		await pages.more();
		expect(words(pages)).toBe('aBbcdefgh');
	});

	it('asks with large pages, at most 100 at once', async () => {
		server = Array.from({ length: 300 }, (_, i) => ({ id: 'i' + i, word: '.' }));
		const pages = make(60);

		for (let i = 0; i < 4; i++) {
			await pages.more();
		}

		asked.mockClear();
		await pages.again();
		expect(asked.mock.calls.map(([, limit]) => limit)).toEqual([100, 100, 100]);
		expect(pages.items).toHaveLength(300);
	});

	it('does not flicker: the old items stay until the new ones are complete', async () => {
		const pages = make();
		await pages.more();
		server = letters('xyz');
		const run = pages.again();
		expect(words(pages)).toBe('abc');
		await run;
		expect(words(pages)).toBe('xyz');
		expect(pages.ended).toBe(true);
	});

	it('keeps the old items when it does not work', async () => {
		let works = true;
		const pages = new Pages<Item>((request) => (works ? question(request) : Promise.reject(new Problem('no-answer', 0, ''))), 3);
		await pages.more();
		works = false;
		await pages.again();
		expect(words(pages)).toBe('abc');
		expect(pages.problem?.kind).toBe('no-answer');
		works = true;
		await pages.again();
		expect(pages.problem).toBeUndefined();
	});

	// The last item can be gone when the next page is asked for. Then the list begins anew by itself.
	it('begins anew when the place is lost', async () => {
		const pages = make();
		await pages.more();
		server = letters('abxyz');
		await pages.more();
		expect(pages.problem).toBeUndefined();
		expect(words(pages).startsWith('abx')).toBe(true);
	});

	it('wins over a page that is still on its way', async () => {
		const pages = make();
		await pages.more();
		const slow = pages.more();
		server = letters('xyz');
		await pages.again();
		await slow;
		expect(words(pages)).toBe('xyz');
	});
});

describe('coming back', () => {
	it('gives the same list for the same address', async () => {
		const first = keepPages('/books?order=added', make);
		await first.more();
		expect(keepPages('/books?order=added', make)).toBe(first);
		expect(keepPages('/books', make)).not.toBe(first);
	});

	it('forgets everything after a sign-out', () => {
		const first = keepPages('/books', make);
		forgetPages();
		expect(keepPages('/books', make)).not.toBe(first);
	});

	// A whole day in one tab must not fill the memory.
	it('keeps the last ten lists only', () => {
		const lists = Array.from({ length: 11 }, (_, i) => keepPages('/' + i, make));
		expect(keepPages('/10', make)).toBe(lists[10]);
		expect(keepPages('/1', make)).toBe(lists[1]);
		expect(keepPages('/0', make)).not.toBe(lists[0]);
	});
});
