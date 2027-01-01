import { render } from 'svelte/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocked = vi.hoisted(() => ({
	session: { state: 'setup', isOwner: true, user: null, signIn: vi.fn(), setUp: vi.fn(), start: vi.fn() },
	live: { version: 0, scan: null as unknown, start: vi.fn(), stop: vi.fn() }
}));

vi.mock('../src/lib/api/session.svelte', () => ({ session: mocked.session }));
vi.mock('../src/lib/api/live.svelte', () => ({ live: mocked.live }));

import SignIn from '../src/lib/welcome/SignIn.svelte';
import SetUp from '../src/lib/welcome/SetUp.svelte';
import FirstSteps from '../src/lib/library/FirstSteps.svelte';
import ScanProgress from '../src/lib/library/ScanProgress.svelte';

const scan = { startedAt: '2026-01-01T00:00:00Z', libraryId: 'l', folderId: 'f', phase: 'OPENING', done: 1234, total: 5000, stopping: false } as const;
const source = { id: 'f', libraryId: 'l', state: 'NEVER_SCANNED', lastGoodScanAt: null } as const;
const library = { id: 'l', name: 'Novels', kind: 'EBOOK', books: 0, editable: true, sources: [source] } as const;
const inputs = (body: string) => Object.fromEntries([...body.matchAll(/<input[^>]*>/g)].map(([tag]) => [tag.match(/ name="([^"]*)"/)?.[1], tag]));

beforeEach(() => {
	mocked.session.isOwner = true;
	mocked.live.scan = null;
});

describe('signing in', () => {
	const { body } = render(SignIn);

	// These words tell a password manager what each field is for.
	it('works with a password manager', () => {
		const fields = inputs(body);

		expect(Object.keys(fields)).toEqual(['username', 'password']);
		expect(fields.username).toContain('autocomplete="username"');
		expect(fields.password).toContain('autocomplete="current-password"');
		expect(body).toMatch(/<form[^]*type="submit"[^]*<\/form>/);
	});

	it('says what to do without a password', () => {
		expect(body).toContain('reset-password');
	});
});

describe('the first account', () => {
	const { body } = render(SetUp);

	// Nobody has to open a terminal to begin.
	it('needs no command', () => {
		expect(body).not.toContain('docker');
		expect(body).toContain('Make your account. It owns this library.');
		expect(body).toContain('Go on');
		expect(body).toContain('Step 1 of 2');
	});

	it('asks for a name, an email that may stay empty, and a new password twice', () => {
		const fields = inputs(body);

		expect(Object.keys(fields)).toEqual(['username', 'email', 'password', 'again']);
		expect(fields.email).toContain('type="email"');
		expect(fields.email).not.toContain('required');
		expect(fields.password).toContain('autocomplete="new-password"');
		expect(fields.again).toContain('autocomplete="new-password"');
	});
});

describe('the progress of a scan', () => {
	it('says how far it is, in words and as a bar', () => {
		const { body } = render(ScanProgress, { props: { scan } });

		expect(body).toContain('Reading titles and covers');
		expect(body).toContain('1,234 of 5,000');
		expect(body).toMatch(/<progress[^>]*max="5000"/);
		expect(body).toMatch(/<progress[^>]*value="1234"/);
	});

	// Nobody knows the number of files before they are counted. A bar with 0 of 0 would look stuck.
	it('has a bar without a number while it is looking for files', () => {
		const { body } = render(ScanProgress, { props: { scan: { ...scan, phase: 'LISTING', done: 0, total: 0 } } });

		expect(body).toMatch(/<progress/);
		expect(body).not.toMatch(/<progress[^>]*value=/);
		expect(body).not.toContain('0 of 0');
	});

	it('lets only the owner stop it, and only once', () => {
		expect(render(ScanProgress, { props: { scan } }).body).toContain('Stop');
		expect(render(ScanProgress, { props: { scan: { ...scan, stopping: true } } }).body).toContain('Stopping');
		mocked.session.isOwner = false;
		expect(render(ScanProgress, { props: { scan } }).body).not.toContain('<button');
	});
});

describe('the first steps', () => {
	const steps = (libraries: unknown[]) => render(FirstSteps, { props: { libraries: libraries as [] } }).body;

	it('lets the owner choose a folder', () => {
		expect(steps([])).toContain('Where are your books?');
		expect(steps([])).toContain('Almagest only reads this folder. It never changes it.');
		expect(steps([])).toContain('Step 2 of 2');
	});

	it('tells a reader to wait for the owner', () => {
		mocked.session.isOwner = false;
		const body = steps([]);

		expect(body).not.toContain('Where are your books?');
		expect(body).toContain('The owner of this server has not added any books yet.');
	});

	it('offers the scan of a library that was never scanned', () => {
		expect(steps([library])).toContain('Scan now');
		mocked.session.isOwner = false;
		expect(steps([library])).not.toContain('Scan now');
	});

	it('shows the progress in place of the button', () => {
		mocked.live.scan = scan;
		const body = steps([library]);

		expect(body).toContain('1,234 of 5,000');
		expect(body).not.toContain('Scan now');
	});

	it('says what it looks for when a good scan found nothing', () => {
		const body = steps([{ ...library, sources: [{ ...source, state: 'OK', lastGoodScanAt: '2026-01-01T00:00:00Z' }] }]);

		expect(body).toContain('No ebooks were found');
		expect(body).toContain('EPUB');
	});

	it('does not say that a library is empty when its storage is off', () => {
		const body = steps([{ ...library, sources: [{ ...source, state: 'UNREACHABLE' }] }]);

		expect(body).toContain('does not answer');
		expect(body).not.toContain('No ebooks were found');
	});

	// Audio files are found, but they make no book before the phase for audiobooks.
	it('says that audiobooks are not shown yet', () => {
		const body = steps([{ ...library, kind: 'AUDIOBOOK', sources: [{ ...source, state: 'OK', lastGoodScanAt: '2026-01-01T00:00:00Z' }] }]);

		expect(body).toContain('Audiobooks are not shown yet');
		expect(body).not.toContain('No ebooks were found');
	});
});
