import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocked = vi.hoisted(() => ({ ask: vi.fn() }));

vi.mock('../src/lib/api/client', async (original) => ({
	...(await original<typeof import('../src/lib/api/client')>()),
	ask: mocked.ask
}));

import { Problem } from '../src/lib/api/client';
import { FolderChoice } from '../src/lib/library/folder-choice.svelte';

// What the server has: two allowed folders, or one, and folders in them.
let tree: Record<string, { parent: string; folders: string[]; more?: boolean } | string>;

const name = (path: string) => path.slice(path.lastIndexOf('/') + 1);

beforeEach(() => {
	tree = {
		'': { parent: '', folders: ['/library'] },
		'/library': { parent: '', folders: ['/library/Novels', '/library/Science'] },
		'/library/Novels': { parent: '/library', folders: [], more: true },
		'/library/Science': 'storage-off'
	};
	mocked.ask.mockReset().mockImplementation(async (question: string, request: { body: { path: string } }) => {
		expect(question).toBe('listFolders');
		const path = request.body.path;
		const entry = tree[path] ?? 'folder-missing';

		if (typeof entry === 'string') {
			throw new Problem(entry, 503, '');
		}

		return { path, parent: entry.parent, more: entry.more ?? false, folders: entry.folders.map((folder) => ({ name: name(folder), path: folder })) };
	});
});

describe('looking around', () => {
	// Most people have only /library. A list with one entry would be a question without a choice.
	it('opens the only allowed folder at once', async () => {
		const choice = new FolderChoice();
		await choice.start();

		expect(choice.list?.path).toBe('/library');
		expect(choice.list?.folders.map((folder) => folder.name)).toEqual(['Novels', 'Science']);
		expect(choice.canGoUp).toBe(false);
		expect(choice.canUse).toBe(true);
	});

	it('shows several allowed folders, and the list itself cannot be used', async () => {
		tree[''] = { parent: '', folders: ['/library', '/more'] };
		tree['/more'] = { parent: '', folders: [] };
		const choice = new FolderChoice();
		await choice.start();

		expect(choice.list?.path).toBe('');
		expect(choice.canUse).toBe(false);
		await choice.open('/more');
		expect(choice.canUse).toBe(true);
		expect(choice.canGoUp).toBe(true);
		await choice.up();
		expect(choice.list?.path).toBe('');
	});

	it('goes in and out again, and names the library after the folder', async () => {
		const choice = new FolderChoice();
		await choice.start();
		expect(choice.name).toBe('My books');
		await choice.open('/library/Novels');
		expect(choice).toMatchObject({ canGoUp: true, name: 'Novels' });
		expect(choice.list?.more).toBe(true);
		await choice.up();
		expect(choice.list?.path).toBe('/library');
		expect(choice).toMatchObject({ canGoUp: false, name: 'My books' });
	});

	it('leaves a name that somebody typed', async () => {
		const choice = new FolderChoice();
		await choice.start();
		choice.name = 'For the children';
		await choice.open('/library/Novels');

		expect(choice.name).toBe('For the children');
	});

	it('stays where it is when a folder cannot be opened', async () => {
		const choice = new FolderChoice();
		await choice.start();
		await choice.open('/library/Science');

		expect(choice.problem?.kind).toBe('storage-off');
		expect(choice.list?.path).toBe('/library');
		await choice.open('/library/Novels');
		expect(choice.problem).toBeUndefined();
	});

	// In a new container nobody has connected a folder yet. The page then shows what to write into compose.yaml.
	it('knows when there is no /library at all', async () => {
		delete tree['/library'];
		const choice = new FolderChoice();
		await choice.start();

		expect(choice.nothingConnected).toBe(true);
		expect(choice.canUse).toBe(false);
		tree['/library'] = { parent: '', folders: [] };
		await choice.start();
		expect(choice.nothingConnected).toBe(false);
		expect(choice.list?.path).toBe('/library');
	});
});

describe('using a folder', () => {
	const library = { id: 'lib1', name: 'Novels', kind: 'EBOOK', books: 0, editable: true, sources: [] };

	it('makes the library and starts its scan', async () => {
		const choice = new FolderChoice();
		await choice.start();
		await choice.open('/library/Novels');
		mocked.ask.mockReset().mockResolvedValueOnce(library).mockResolvedValueOnce({ running: null });

		expect(await choice.use()).toBe(true);
		expect(mocked.ask.mock.calls).toEqual([
			['addLibrary', { body: { name: 'Novels', kind: 'EBOOK', path: '/library/Novels' } }],
			['startScan', { body: { id: 'lib1' } }]
		]);
	});

	it('says why it did not work', async () => {
		const choice = new FolderChoice();
		await choice.start();
		mocked.ask.mockReset().mockRejectedValueOnce(new Problem('folder-used', 409, ''));

		expect(await choice.use()).toBe(false);
		expect(choice.problem?.kind).toBe('folder-used');
		expect(mocked.ask).toHaveBeenCalledTimes(1);
	});

	// The library exists then. The home page shows it with a button for the scan, so this is not a failure.
	it.each(['scan-running', 'no-answer'])('is done when only the scan does not start: %s', async (kind) => {
		const choice = new FolderChoice();
		await choice.start();
		mocked.ask.mockReset().mockResolvedValueOnce(library).mockRejectedValueOnce(new Problem(kind, 409, ''));

		expect(await choice.use()).toBe(true);
	});

	it('does not make two libraries from two quick presses', async () => {
		const choice = new FolderChoice();
		await choice.start();
		mocked.ask.mockReset().mockResolvedValue(library);
		await Promise.all([choice.use(), choice.use()]);

		expect(mocked.ask.mock.calls.filter(([question]) => question === 'addLibrary')).toHaveLength(1);
	});
});
