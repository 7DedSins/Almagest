import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const mocked = vi.hoisted(() => ({ ask: vi.fn() }));

vi.mock('../src/lib/api/client', async (original) => ({
	...(await original<typeof import('../src/lib/api/client')>()),
	ask: mocked.ask
}));

import { live } from '../src/lib/api/live.svelte';

// The browser's EventSource, without a server.
class FakeLine extends EventTarget {
	static all: FakeLine[] = [];
	readyState = 0;

	constructor(readonly url: string) {
		super();
		FakeLine.all.push(this);
	}

	close() {
		this.readyState = 2;
	}

	open() {
		this.readyState = 1;
		this.dispatchEvent(new Event('open'));
	}

	send(name: string, data: unknown = {}) {
		this.dispatchEvent(new MessageEvent(name, { data: JSON.stringify(data) }));
	}

	// "again" is true when the browser tries again by itself, and false when the server refused.
	fail(again: boolean) {
		this.readyState = again ? 0 : 2;
		this.dispatchEvent(new Event('error'));
	}
}

class FakeDocument extends EventTarget {
	visibilityState = 'visible';

	turn(state: 'visible' | 'hidden') {
		this.visibilityState = state;
		this.dispatchEvent(new Event('visibilitychange'));
	}
}

const scan = { startedAt: '', libraryId: 'l', folderId: 'f', phase: 'OPENING', done: 3, total: 9, stopping: false };
let page: FakeDocument;

// The lines that are open or that the browser is opening now.
const openLines = () => FakeLine.all.filter((line) => line.readyState !== 2);
const line = () => openLines()[0];

beforeEach(() => {
	vi.useFakeTimers();
	mocked.ask.mockReset().mockResolvedValue({});
	FakeLine.all = [];
	page = new FakeDocument();
	vi.stubGlobal('EventSource', Object.assign(FakeLine, { CONNECTING: 0, OPEN: 1, CLOSED: 2 }));
	vi.stubGlobal('document', page);
	live.start();
});

afterEach(() => {
	live.stop();
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

it('listens at one address with one line', () => {
	expect(openLines().map(({ url }) => url)).toEqual(['/api/v1/events']);
	live.start();
	expect(openLines()).toHaveLength(1);
});

it('counts the first resync five seconds after start', () => {
	const before = live.version;
	line().open();
	vi.advanceTimersByTime(2000);
	line().send('resync');
	vi.advanceTimersByTime(2999);
	expect(live.version).toBe(before);
	vi.advanceTimersByTime(1);
	expect(live.version).toBe(before + 1);
	vi.advanceTimersByTime(5000);
	expect(live.version).toBe(before + 1);
});

it('counts the first resync immediately when the line opens late', () => {
	const before = live.version;
	vi.advanceTimersByTime(5000);
	expect(live.version).toBe(before);
	line().open();
	line().send('resync');
	expect(live.version).toBe(before + 1);
});

it('counts a resync on a replacement line', () => {
	const before = live.version;
	line().send('resync');
	page.turn('hidden');
	page.turn('visible');
	line().send('resync');
	expect(live.version).toBe(before + 1);
});

// In a scan of thousands of books the library changes every two seconds. The first change is shown at once, the others together.
it('tells it at most every five seconds, and never forgets the last change', () => {
	line().open();
	line().send('resync');
	line().send('library-changed');
	const before = live.version;

	for (let i = 0; i < 4; i++) {
		vi.advanceTimersByTime(1000);
		line().send('library-changed');
	}

	expect(live.version).toBe(before);
	vi.advanceTimersByTime(1000);
	expect(live.version).toBe(before + 1);
	vi.advanceTimersByTime(60_000);
	expect(live.version).toBe(before + 1);
});

it('knows how far a scan is', () => {
	line().open();
	line().send('scan-started', { running: { ...scan, phase: 'LISTING', done: 0, total: 0 } });
	expect(live.scan?.phase).toBe('LISTING');
	line().send('scan-progress', { running: scan });
	expect(live.scan).toEqual(scan);
	line().send('scan-finished', { running: null });
	expect(live.scan).toBeNull();
});

// After a break nobody knows whether the scan still runs. When it does, the next progress comes within a second.
it('forgets the scan after a break', () => {
	line().open();
	line().send('scan-progress', { running: scan });
	line().send('resync');
	expect(live.scan).toBeNull();
});

// A browser has only six lines to one server over plain HTTP, and the server has twenty. Tabs that nobody sees must not take them.
it('gives the line back while nobody looks', () => {
	line().open();
	page.turn('hidden');
	expect(openLines()).toHaveLength(0);
	page.turn('visible');
	expect(openLines()).toHaveLength(1);
});

it('does not begin while nobody looks', () => {
	live.stop();
	FakeLine.all = [];
	page.visibilityState = 'hidden';
	live.start();
	expect(FakeLine.all).toHaveLength(0);
	page.turn('visible');
	expect(openLines()).toHaveLength(1);
});

it('leaves a short break to the browser', () => {
	line().open();
	line().fail(true);
	vi.advanceTimersByTime(60_000);
	expect(FakeLine.all).toHaveLength(1);
	expect(mocked.ask).not.toHaveBeenCalled();
});

// The browser does not say why it was refused: no free line, or a sign-in that is over. One question finds it out.
it('asks every 30 seconds when the server refuses the line', () => {
	line().fail(false);
	expect(openLines()).toHaveLength(0);
	expect(mocked.ask.mock.calls).toEqual([['getCurrentSignIn']]);
	const before = live.version;
	vi.advanceTimersByTime(30_000);
	expect(live.version).toBe(before + 1);
	expect(openLines()).toHaveLength(1);
	line().fail(false);
	vi.advanceTimersByTime(30_000);
	expect(live.version).toBe(before + 2);
	expect(openLines()).toHaveLength(1);
});

it('stops for good', () => {
	line().open();
	line().send('scan-progress', { running: scan });
	line().send('resync');
	line().send('library-changed');
	const stopped = line();
	live.stop();
	const before = live.version;
	stopped.send('library-changed');
	page.turn('hidden');
	page.turn('visible');
	vi.advanceTimersByTime(60_000);
	expect(openLines()).toHaveLength(0);
	expect(live.version).toBe(before);
	expect(live.scan).toBeNull();
});

it('does not come back after it was stopped while the server refused', () => {
	line().fail(false);
	live.stop();
	vi.advanceTimersByTime(60_000);
	expect(openLines()).toHaveLength(0);
});
