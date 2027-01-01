import { render } from 'svelte/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocked = vi.hoisted(() => ({
	page: { status: 200, url: new URL('http://host/'), params: {} as Record<string, string> },
	session: { state: 'signed-in', isOwner: false, user: { id: 'u', username: 'anna', role: 'reader' } },
	live: { version: 0, scan: null as unknown },
	libraries: { list: undefined as unknown, problem: undefined as unknown, nameOf: (id: string) => (id === 'l' ? 'Novels' : undefined) }
}));

vi.mock('$app/state', () => ({ page: mocked.page }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('../src/lib/api/session.svelte', () => ({ session: mocked.session }));
vi.mock('../src/lib/api/live.svelte', () => ({ live: mocked.live }));
vi.mock('../src/lib/library/libraries.svelte', () => ({ libraries: mocked.libraries }));

import { coverAddress, coverColour, coverSet } from '../src/lib/books/covers';
import Cover from '../src/lib/books/Cover.svelte';
import Shelf from '../src/lib/books/Shelf.svelte';
import SourceNotice from '../src/lib/library/SourceNotice.svelte';
import Menu from '../src/lib/ui/Menu.svelte';

const key = 'ab'.repeat(16);
const cover = { key, ratio: 0.66, colors: ['#112233', '#445566', '#778899'], thumbHash: '' };
const book = {
	id: 'b1', libraryId: 'l', title: 'Glass Hollow', subtitle: '', authors: [{ id: 'a1', name: 'Mira Vale' }, { id: 'a2', name: 'Jon Hale' }],
	series: [{ id: 's1', name: 'Sand', number: '2.5' }], cover, formats: ['EPUB'], addedAt: '2026-01-01T00:00:00Z', missing: false
};
const single = { id: 'b:b1', series: null, books: 1, book };
const series = { id: 's:s1', series: { id: 's1', name: 'Sand' }, books: 12, book };
const shelf = (cards: unknown[]) => render(Shelf, { props: { cards: cards as [] } }).body;
const source = { id: 'f', libraryId: 'l', state: 'OK', lastGoodScanAt: '2026-12-29T12:00:00Z' } as const;
const notice = (sources: unknown[]) => render(SourceNotice, { props: { sources: sources as [] } }).body;

beforeEach(() => {
	mocked.session.isOwner = false;
	mocked.libraries.list = undefined;
	mocked.page.url = new URL('http://host/');
});

describe('a cover', () => {
	it('is asked for in three widths', () => {
		expect(coverAddress(key, 320)).toBe(`/api/v1/covers/${key}/320.jpg`);
		expect(coverSet(key)).toBe(`/api/v1/covers/${key}/160.jpg 160w, /api/v1/covers/${key}/320.jpg 320w, /api/v1/covers/${key}/640.jpg 640w`);
	});

	// These values go into the address of a picture and into a style, so nothing else may get through.
	it('takes only keys and colours that look like ones', () => {
		expect(coverSet('../../auth/logout')).toBeUndefined();
		expect(coverSet(key + '/../../auth/logout')).toBeUndefined();
		expect(coverSet('x' + key)).toBeUndefined();
		expect(coverSet(key.toUpperCase())).toBeUndefined();
		expect(coverColour(cover)).toBe('#445566');
		expect(coverColour({ ...cover, colors: ['#112233', 'red;background:url(//x)'] })).toBeUndefined();
		expect(coverColour({ ...cover, colors: [] })).toBeUndefined();
		expect(coverColour(null)).toBeUndefined();
	});

	it('has no words for screen readers, because the title stands below it', () => {
		const { body } = render(Cover, { props: { book, sizes: '10rem' } });

		expect(body).toMatch(/<img[^>]* alt=""/);
		expect(body).toMatch(/<img[^>]* loading="lazy"/);
		expect(body).toContain('sizes="10rem"');
		expect(body).toContain('#445566');
	});

	it('is the title in letters when there is no picture', () => {
		const { body } = render(Cover, { props: { book: { ...book, cover: null, title: '<b>Glass Hollow</b>' }, sizes: '10rem' } });

		expect(body).not.toContain('<img');
		expect(body).toContain('&lt;b>Glass Hollow&lt;/b>');
		expect(body).toContain('Mira Vale');
		expect(body).toContain('aria-hidden="true"');
	});
});

describe('the shelf', () => {
	it('is a list', () => {
		const body = shelf([single, series]);

		expect(body).toMatch(/<ul[^>]*role="list"/);
		expect(body.match(/<li/g)).toHaveLength(2);
	});

	it('leads from a book to its page, and names the people and the series', () => {
		const body = shelf([single]);

		expect(body).toMatch(/<a[^>]*href="\/book\/b1"/);
		expect(body).toContain('Mira Vale, Jon Hale');
		expect(body).toContain('Sand 2.5');
		expect(body.match(/<a /g)).toHaveLength(1);
	});

	it('leads from a series to its books, and says how many there are', () => {
		const body = shelf([series]);

		expect(body).toMatch(/<a[^>]*href="\/series\/s1"/);
		expect(body).toContain('Sand');
		expect(body).toContain('12 books');
		expect(body).toContain('Mira Vale');
		expect(body).not.toContain('Glass Hollow');
	});

	it('says that a book is missing', () => {
		expect(shelf([{ ...single, book: { ...book, missing: true } }])).toContain('File not found');
		expect(shelf([single])).not.toContain('File not found');
	});

	it('shows hostile names as letters', () => {
		const bad = '<img src=x onerror=alert(1)>';
		const body = shelf([{ ...single, book: { ...book, title: bad, authors: [{ id: 'a', name: bad }] } }, { ...series, series: { id: 's', name: bad } }]);

		expect(body).not.toContain(bad);
	});

	it('puts ids into the address safely', () => {
		expect(shelf([{ ...single, book: { ...book, id: 'a/b?c' } }])).toContain('href="/book/a%2Fb%3Fc"');
	});
});

describe('the notice about the storage', () => {
	it('is silent when everything is fine', () => {
		expect(notice([source, source])).not.toMatch(/[a-z]{4,}</);
	});

	it.each([
		['UNREACHABLE', 'does not answer'],
		['DEGRADED', 'could not be read'],
		['STALE', 'Many files'],
		['NEVER_SCANNED', 'not scanned yet']
	])('explains %s', (state, words) => {
		const body = notice([source, { ...source, state }]);

		expect(body).toContain('Novels');
		expect(body).toContain(words);
	});

	it('says how old the list is, when that is known', () => {
		expect(notice([{ ...source, state: 'UNREACHABLE' }])).toContain('29 December 2026');
		expect(notice([{ ...source, state: 'UNREACHABLE', lastGoodScanAt: null }])).not.toContain('undefined');
	});

	// Two folders of one library that are both off are one trouble for a reader.
	it('says the same thing once', () => {
		const body = notice([{ ...source, state: 'UNREACHABLE' }, { ...source, id: 'g', state: 'UNREACHABLE' }]);

		expect(body.match(/does not answer/g)).toHaveLength(1);
	});

	it('gives the reason only when the server does, which is for the owner', () => {
		expect(notice([{ ...source, state: 'UNREACHABLE', path: '/library/Novels', detail: 'no such <folder>' }])).toContain('no such &lt;folder>');
	});

	it('has a name for a library that the page does not know yet', () => {
		expect(notice([{ ...source, libraryId: 'new', state: 'UNREACHABLE' }])).toContain('The storage of a library does not answer.');
	});
});

describe('the libraries in the menu', () => {
	it('leads to each one and marks the open one', () => {
		mocked.libraries.list = [
			{ id: 'l', name: 'Novels', kind: 'EBOOK', books: 1412, editable: false, sources: [] },
			{ id: 'm.x', name: 'Science', kind: 'EBOOK', books: 88, editable: false, sources: [] }
		];
		mocked.page.url = new URL('http://host/library/l');
		const { body } = render(Menu);

		expect(body).toMatch(/<a[^>]*href="\/library\/l"[^>]*aria-current="page"/);
		expect(body).toMatch(/<a[^>]*href="\/library\/m\.x"/);
		expect(body).toContain('1,412');
		// One place is marked, not the library and the entry "Library" together.
		expect(body.match(/aria-current="page"/g)).toHaveLength(1);
	});
});
