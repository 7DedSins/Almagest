import { createRawSnippet } from 'svelte';
import { render } from 'svelte/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocked = vi.hoisted(() => ({
	page: { status: 200, url: new URL('http://host/settings'), route: { id: '/settings' }, params: {} },
	session: { state: 'signed-in', isOwner: true, passwordIsMade: false, user: { id: 'u1', username: 'anna', role: 'owner' }, signOut: vi.fn() },
	live: { version: 0, scan: null as unknown },
	libraries: { list: [], problem: undefined, refresh: vi.fn(), nameOf: () => 'Novels' },
	theme: { name: 'celestial', choose: vi.fn() }
}));

vi.mock('$app/state', () => ({ page: mocked.page }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('../src/lib/api/session.svelte', () => ({ session: mocked.session }));
vi.mock('../src/lib/api/live.svelte', () => ({ live: mocked.live }));
vi.mock('../src/lib/library/libraries.svelte', () => ({ libraries: mocked.libraries }));
vi.mock('../src/lib/ui/theme.svelte', () => ({ theme: mocked.theme }));

import { outcome, waitingRun } from '../src/lib/library/runs';
import LibraryCard from '../src/lib/library/LibraryCard.svelte';
import DeviceList from '../src/lib/settings/DeviceList.svelte';
import ReaderList from '../src/lib/settings/ReaderList.svelte';
import Settings from '../src/routes/settings/+layout.svelte';
import Account from '../src/routes/settings/+page.svelte';
import ChangePassword from '../src/lib/settings/ChangePassword.svelte';
import Confirm from '../src/lib/ui/Confirm.svelte';
import Secret from '../src/lib/ui/Secret.svelte';

const run = { id: 'r1', folderId: 'f', startedAt: '2026-12-29T12:00:00Z', finishedAt: '2026-12-29T12:01:00Z', outcome: 'OK' as string | null, seen: 500, new: 3, changed: 1, lost: 0, detail: '' };
const source = { id: 'f', libraryId: 'l', state: 'OK', lastGoodScanAt: '2026-12-29T12:01:00Z', path: '/library/Novels', detail: '' };
const library = { id: 'l', name: 'Novels', kind: 'EBOOK', books: 500, editable: true, sources: [source] };
const text = (words: string) => createRawSnippet(() => ({ render: () => `<p>${words}</p>` }));
const card = (changes: object = {}, runs: unknown[] = [run]) => render(LibraryCard, { props: { library: { ...library, ...changes } as never, runs: runs as [] } }).body;

beforeEach(() => {
	mocked.session.isOwner = true;
	mocked.live.scan = null;
});

describe('the words for a scan', () => {
	it.each([
		['OK', 'Everything was read'],
		['PARTIAL', 'Some folders could not be read'],
		['REJECTED_SHRINK', '40 files were gone, so nothing was changed'],
		['REJECTED_EMPTY', 'The folder was empty, so nothing was changed'],
		['FAILED', 'Did not finish'],
		[null, 'Did not finish']
	])('%s is "%s"', (result, words) => {
		expect(outcome({ ...run, outcome: result, lost: 40 } as never)).toBe(words);
	});

	it('knows a scan that runs now', () => {
		expect(outcome({ ...run, outcome: null, finishedAt: null } as never, true)).toBe('Running now');
	});

	// Only the newest scan of a folder counts. When a later one was good, the old question is answered.
	it('asks about lost files only after the newest scan of a folder', () => {
		const rejected = { ...run, id: 'r2', outcome: 'REJECTED_SHRINK', lost: 40 };

		expect(waitingRun([rejected, run] as never, 'f')).toEqual(rejected);
		expect(waitingRun([run, rejected] as never, 'f')).toBeUndefined();
		expect(waitingRun([{ ...run, folderId: 'other' }, rejected] as never, 'f')).toEqual(rejected);
		expect(waitingRun([], 'f')).toBeUndefined();
	});

	// A scan that somebody stopped, or that runs now, says nothing about the lost files.
	it('looks past scans that did not finish', () => {
		const rejected = { ...run, id: 'r2', outcome: 'REJECTED_EMPTY', lost: 500 };

		expect(waitingRun([{ ...run, outcome: 'FAILED' }, { ...run, outcome: null }, rejected] as never, 'f')).toEqual(rejected);
	});
});

describe('a library for its owner', () => {
	it('shows where it is, how it is, and what can be done', () => {
		const body = card();

		for (const words of ['Novels', '500 books', '/library/Novels', '29 December 2026', 'Scan now', 'Rename', 'Remove']) {
			expect(body, words).toContain(words);
		}
	});

	it('cannot be changed here when it is in the settings file, but can be scanned', () => {
		const body = card({ editable: false });

		expect(body).toContain('settings file');
		expect(body).toContain('Scan now');
		expect(body).not.toMatch(/>\s*Rename\s*</);
		expect(body).not.toMatch(/>\s*Remove\s*</);
	});

	it('shows the number of lost files and asks a person', () => {
		const body = card({ sources: [{ ...source, state: 'STALE' }] }, [{ ...run, outcome: 'REJECTED_SHRINK', lost: 1412 }]);

		expect(body).toContain('1,412 files');
		expect(body).toContain('These files are really gone');
		expect(card()).not.toContain('These files are really gone');
	});

	it('says why a storage is off', () => {
		const body = card({ sources: [{ ...source, state: 'UNREACHABLE', detail: 'no such <folder>' }] });

		expect(body).toContain('does not answer');
		expect(body).toContain('no such &lt;folder>');
	});

	it('offers no second scan while one runs', () => {
		mocked.live.scan = { startedAt: '', libraryId: 'l', folderId: 'f', phase: 'LISTING', done: 0, total: 0, stopping: false };
		const body = card();

		expect(body).toContain('Looking for books');
		expect(body).not.toMatch(/>\s*Scan now\s*</);
	});

	it('offers both ways to sort a browser library', () => {
		const body = card();

		expect(body).toContain('Sort by');
		expect(body).toContain('What the books say');
		expect(card({ editable: false })).toContain('sort_by');
	});
});

describe('the devices', () => {
	const device = { id: 'c1', kind: 'session', label: 'Firefox on Windows', createdAt: '2026-12-28T12:00:00Z', lastUsedAt: '2026-12-29T12:00:00Z', expiresAt: null, current: false };
	const list = (items: unknown[]) => render(DeviceList, { props: { items: items as [], onchange: () => {} } }).body;

	it('names each one with its kind and its last use', () => {
		const body = list([{ ...device, current: true }, { ...device, id: 'c2', kind: 'app_token', label: '<b>Phone</b>', lastUsedAt: null }, { ...device, id: 'c3', kind: 'scan_token', label: 'uploads' }]);

		for (const words of ['Firefox on Windows', 'This browser', 'App', 'Scan token', 'uploads', '29 December 2026', 'Never used']) {
			expect(body, words).toContain(words);
		}

		expect(body).not.toContain('<b>Phone');
	});

	it('calls an app password by its name', () => {
		expect(list([{ ...device, id: 'c4', kind: 'app_password', label: 'e-reader' }])).toContain('App password');
	});

	it('names the browser when offering to end the current sign-in', () => {
		expect(list([{ ...device, current: true }])).toMatch(/End[^]*this browser/);
		const body = list([device]);
		expect(body).toMatch(/<button/);
		// Ten buttons called "End" are the same for a screen reader, so each one names its device.
		expect(body).toMatch(/End[^]*Firefox on Windows/);
	});
});

describe('the readers', () => {
	const reader = { id: 'u2', username: 'bob', role: 'reader', createdAt: '2026-12-28T12:00:00Z', blocked: false };
	const list = (items: unknown[]) => render(ReaderList, { props: { items: items as [], onchange: () => {} } }).body;

	it('offers what fits to each reader', () => {
		const open = list([reader]);
		expect(open).toContain('bob');
		expect(open).toContain('New password');
		expect(open).toMatch(/>\s*Block\s*</);
		expect(open).not.toContain('Delete for ever');

		const blocked = list([{ ...reader, blocked: true }]);
		expect(blocked).toContain('Blocked');
		expect(blocked).toContain('Let in again');
		expect(blocked).toContain('Delete for ever');
		expect(blocked).not.toMatch(/>\s*Block\s*</);
	});

	it('leaves the owner out, because nothing here can change that account', () => {
		const body = list([{ ...reader, id: 'u1', username: 'anna', role: 'owner' }]);

		expect(body).not.toContain('anna');
		expect(body).toContain('No other readers yet');
	});
});

describe('the settings', () => {
	it('lead only the owner to libraries and readers', () => {
		const { body } = render(Settings, { props: { children: text('Account') } });
		expect(body).toContain('href="/settings/libraries"');
		expect(body).toContain('href="/settings/people"');
		mocked.session.isOwner = false;
		const reader = render(Settings, { props: { children: text('Account') } }).body;
		expect(reader).not.toContain('/settings/libraries');
		expect(reader).not.toContain('/settings/people');
	});

	it('let everybody choose a new password', () => {
		mocked.session.isOwner = false;
		expect(render(Account).body).toContain('Changing your password signs out all other browsers.');
		const { body } = render(ChangePassword);
		const fields = [...body.matchAll(/<input[^>]*type="password"[^>]*>/g)].map(([tag]) => tag);

		expect(fields.map((tag) => tag.match(/ name="([^"]*)"/)?.[1])).toEqual(['old', 'new', 'again']);
		expect(fields[0]).toContain('autocomplete="current-password"');
		expect(fields[1]).toContain('autocomplete="new-password"');
	});
});

describe('the shared windows', () => {
	it('asks a question with a name and two answers', () => {
		const { body } = render(Confirm, { props: { title: 'Delete bob?', action: 'Delete for ever', danger: true, children: text('All places go.'), onconfirm: async () => {}, onclose: () => {} } });

		expect(body).toMatch(/<dialog[^>]*aria-labelledby="([^"]+)"[^]*<h2[^>]*id="\1"[^>]*>Delete bob\?/);
		expect(body.indexOf('Cancel')).toBeLessThan(body.indexOf('Delete for ever'));
	});

	it('shows a secret as letters, with a name', () => {
		const { body } = render(Secret, { props: { label: 'The password of bob', secret: 'K7QMX-<2>', ondone: () => {} } });

		expect(body).toContain('K7QMX-&lt;2>');
		expect(body).toContain('shown only now');
	});
});
