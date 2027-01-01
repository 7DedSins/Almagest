import { render } from 'svelte/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocked = vi.hoisted(() => ({
	page: { status: 200, url: new URL('http://host/book/b1'), params: { id: 'b1' } as Record<string, string> },
	session: { state: 'signed-in', isOwner: false, user: { id: 'u', username: 'anna', role: 'reader' } },
	live: { version: 0, scan: null },
	libraries: { list: undefined, problem: undefined, nameOf: () => 'Novels' }
}));

vi.mock('$app/state', () => ({ page: mocked.page }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('../src/lib/api/session.svelte', () => ({ session: mocked.session }));
vi.mock('../src/lib/api/live.svelte', () => ({ live: mocked.live }));
vi.mock('../src/lib/library/libraries.svelte', () => ({ libraries: mocked.libraries }));

import BookDetails from '../src/lib/books/BookDetails.svelte';
import Download from '../src/lib/books/Download.svelte';
import GroupList from '../src/lib/books/GroupList.svelte';
import SeriesForm from '../src/lib/books/SeriesForm.svelte';

const file = { id: 'f1', position: 1, size: 1_572_864, missing: false, problem: null, copy: { state: 'NONE', copied: 0, reason: null } };
const book = {
	id: 'b1', libraryId: 'l', title: 'Glass Hollow', subtitle: 'A desert', authors: [{ id: 'a1', name: 'Mira Vale' }],
	series: [{ id: 's1', name: 'Sand', number: '2.5' }], cover: null, formats: ['EPUB'], addedAt: '2026-12-28T10:00:00Z', missing: false,
	description: 'First line.\nSecond line.', language: 'en', publisher: 'Thimble Press', published: '2019-05-01', identifiers: { isbn: '978-1', uuid: '0000-4a7e' },
	people: [{ id: 'a1', name: 'Mira Vale', role: 'author' }, { id: 'p2', name: 'Jon Hale', role: 'translator' }], subjects: ['Sand', 'Water'],
	editions: [{ id: 'e1', format: 'EPUB', pages: null, files: [file] }, { id: 'e2', format: 'PDF', pages: 412, files: [{ ...file, id: 'f2' }] }],
	sources: [{ id: 'x', libraryId: 'l', state: 'OK', lastGoodScanAt: null }], seriesByHand: false
} as const;
const page = (changes: object = {}) => render(BookDetails, { props: { book: { ...book, ...changes } as never, onchange: () => {} } });

beforeEach(() => {
	mocked.session.isOwner = false;
});

describe('the book page', () => {
	it('shows what the book is', () => {
		const { head, body } = page();

		expect(head).toContain('<title>Glass Hollow - Almagest</title>');

		for (const words of ['A desert', 'EPUB', 'PDF', '412', 'English', 'Thimble Press', '2019', '28 December 2026', 'Water', 'Novels', '978-1', '1.5 MB']) {
			expect(body, words).toContain(words);
		}
	});

	it('leads to the author, the series and the library', () => {
		const { body } = page();

		expect(body).toMatch(/<a[^>]*href="\/author\/a1"[^>]*>\s*Mira Vale/);
		expect(body).toMatch(/<a[^>]*href="\/series\/s1"[^>]*>\s*Sand/);
		expect(body).toMatch(/<a[^>]*href="\/library\/l"/);
		expect(body).toContain('Sand, book 2.5');
		expect(body).not.toContain('4a7e');
	});

	// The list of authors only knows people who wrote a book, so the address of a translator would be empty.
	it('names other people without a link', () => {
		const { body } = page();

		expect(body).toContain('Jon Hale');
		expect(body).toContain('Translator');
		expect(body).not.toContain('/author/p2');
	});

	it('leaves out what is not known', () => {
		const { body } = page({ subtitle: '', series: [], description: '', language: '', publisher: '', published: '', identifiers: {}, subjects: [], people: [], authors: [] });

		for (const words of ['Series', 'Language', 'Publisher', 'Published', 'Subjects', 'undefined', 'null']) {
			expect(body, words).not.toContain(words);
		}
	});

	it('offers a download for each file and says honestly that there is no reading yet', () => {
		const { body } = page();

		expect(body).toContain('Download EPUB (1.5 MB)');
		expect(body).toContain('Download PDF (1.5 MB)');
		expect(body).toContain('Reading in the browser comes with a later version.');
		expect(body).not.toContain('cannot open or download');
		expect(body).not.toMatch(/href="[^"]*read/i);
	});

	it('shows text from strangers as letters', () => {
		const bad = '<script>alert(1)</script>';
		const { head, body } = page({ title: bad, subtitle: bad, description: bad, publisher: bad, subjects: [bad], identifiers: { [bad]: bad }, language: bad, published: bad });

		expect(head + body).not.toContain(bad);
		expect(body).toContain('&lt;script>');
	});

	it('explains a file that is missing or cannot be read', () => {
		expect(page({ missing: true }).body).toContain('The last scans found no files for this book.');
		const broken = page({ editions: [{ ...book.editions[0], files: [{ ...file, problem: 'The ZIP ends too early' }] }] }).body;
		expect(broken).toContain('The ZIP ends too early');
	});

	it('shows the place of the file only when the server tells it, which is for the owner', () => {
		expect(page().body).not.toContain('Path');
		expect(page({ editions: [{ ...book.editions[0], files: [{ ...file, path: 'Mira Vale/Glass Hollow.epub' }] }] }).body).toContain('Mira Vale/Glass Hollow.epub');
	});

	it('lets only the owner change the series', () => {
		expect(page().body).not.toContain('Change the series');
		mocked.session.isOwner = true;
		expect(page().body).toContain('Change the series');
		expect(page({ seriesByHand: true }).body).toContain('Set by hand');
	});

	it('knows odd values', () => {
		// "xx-klingon" is no language that the browser can name, and "in the year of the cat" is no date.
		const { body } = page({ language: 'xx-klingon', published: 'in the year of the cat' });

		expect(body).toContain('xx-klingon');
		expect(body).toContain('in the year of the cat');
	});
});

describe('the form for the series', () => {
	it('begins with what is there now', () => {
		const { body } = render(SeriesForm, { props: { book: book as never, ondone: () => {} } });

		expect(body).toMatch(/<input[^>]*name="series"[^>]*value="Sand"|<input[^>]*value="Sand"[^>]*name="series"/);
		expect(body).toMatch(/value="2.5"/);
		expect(body).toContain('No series');
		expect(body).not.toContain('Use the series from the file');
	});

	it('offers the way back only after a change by hand', () => {
		expect(render(SeriesForm, { props: { book: { ...book, seriesByHand: true } as never, ondone: () => {} } }).body).toContain('Use the series from the file');
	});
});

describe('the list of authors', () => {
	it('leads to each one with its number of books', () => {
		const items = [{ id: 'a/1', name: '<b>Mira</b>', books: 1 }, { id: 'a2', name: 'Jon', books: 1200 }];
		const { body } = render(GroupList, { props: { items, grouped: true } });

		expect(body).toMatch(/href="\/author\/a%2F1"/);
		expect(body).toContain('1 book');
		expect(body).not.toContain('1 books');
		expect(body).toContain('1,200 books');
		expect(body).not.toContain('<b>Mira');
	});
	it('keeps names from the same letter together in the order they arrive', () => {
		const items = [
			{ id: '1', name: 'Vale, Mira', books: 1 },
			{ id: 'unknown', name: '<b>', books: 1 },
			{ id: '2', name: 'Jon Vale', books: 2 }
		];
		const { body } = render(GroupList, { props: { items, grouped: true } });
		expect(body.match(/aria-label="Authors under V"/g)).toHaveLength(1);
		expect(body.indexOf('Vale, Mira')).toBeLessThan(body.indexOf('Jon Vale'));
		expect(body.indexOf('Jon Vale')).toBeLessThan(body.indexOf('Authors under #'));
	});
});

describe('the download of one file', () => {
	const download = (copy: object, id = 'f1') => render(Download, { props: { file: { ...file, id, copy: { copied: 0, reason: null, ...copy } } as never, format: 'EPUB' } }).body;
	const link = /<a[^>]*href="\/api\/v1\/files\/f1\/download"[^>]*>/;

	it('is a button before the copy, and says what happens', () => {
		const body = download({ state: 'NONE' });

		expect(body).toMatch(/<button[^>]*>[\s\S]*Download EPUB \(1\.5 MB\)/);
		expect(body).toContain('Not on this server yet.');
		expect(body).not.toMatch(link);
	});

	it('shows how far the copy is', () => {
		const body = download({ state: 'COPYING', copied: 786_431 });

		expect(body).toContain('While a book is fetched');
		expect(body).toContain('Fetching the book from its storage');
		expect(body).toContain('768 KB of 1.5 MB');
		expect(body).toContain('This happens once.');
		expect(body).toMatch(/<progress[^>]*max="1572864"/);
		expect(body).toMatch(/<progress[^>]*value="786431"/);
		expect(body).not.toMatch(link);
	});

	it('is a link that downloads when the copy is there', () => {
		const body = download({ state: 'READY', copied: 1_572_864 });
		const [found] = body.match(link) ?? [''];

		expect(found).toContain(' download');
		expect(body).toContain('Download EPUB (1.5 MB)');
		expect(body).not.toContain('Not on this server yet.');
	});

	it('keeps strange ids inside the address', () => {
		expect(download({ state: 'READY' }, 'a/b?c')).toContain('href="/api/v1/files/a%2Fb%3Fc/download"');
	});

	it('says why there is no copy, and offers another try', () => {
		for (const [reason, words] of [
			['storage-off', 'The storage with this book does not answer.'],
			['no-space', 'Tell the owner of the server.'],
			['file-changed', 'The file changed since the last scan.'],
			['file-missing', 'The file is not in its folder any more.'],
			['failed', 'The log of the server has the reason.']
		]) {
			const body = download({ state: 'FAILED', reason });

			expect(body, reason).toContain(words);
			expect(body, reason).toContain('Try again');
			expect(body, reason).not.toMatch(link);
		}
	});

	it('tells the owner what to do about a full disk', () => {
		mocked.session.isOwner = true;

		expect(download({ state: 'FAILED', reason: 'no-space' })).toContain('Free some space on its data disk.');
	});
});
