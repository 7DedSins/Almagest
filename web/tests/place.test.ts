import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Problem } from '../src/lib/api/client';
import { EditionPlace, type ReadingPlace } from '../src/lib/reader/place.svelte';

const { ask } = vi.hoisted(() => ({ ask: vi.fn() }));
vi.mock('../src/lib/api/client', async (original) => ({ ...await original<typeof import('../src/lib/api/client')>(), ask }));

const position = (href: string): ReadingPlace => ({
	locator: { href, type: 'application/xhtml+xml' },
	totalProgression: .5
});

const stored = (version: number, href?: string) => ({
	locator: href ? position(href).locator : null, totalProgression: href ? .5 : 0, version, device: '', updatedAt: null
});

const path = { id: 'edition' };
const noAnswer = new Problem('no-answer', 0, '');
const newer = new Problem('newer-place', 409, '');
const advance = vi.advanceTimersByTimeAsync;
let place: EditionPlace;
let page: EventTarget & { visibilityState: string };
let windowEvents: EventTarget;

function pendingSave() {
	let finish!: (value: ReturnType<typeof stored>) => void;
	ask.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
	// finish gets its function only when the save begins.
	return (value: ReturnType<typeof stored>) => finish(value);
}

function saves() {
	return ask.mock.calls.filter(([name]) => name === 'saveProgress').map(([, request]) => request.body);
}

beforeEach(async () => {
	vi.useFakeTimers();
	ask.mockReset();
	windowEvents = new EventTarget();
	page = Object.assign(new EventTarget(), { visibilityState: 'visible' });
	vi.stubGlobal('window', windowEvents);
	vi.stubGlobal('document', page);
	place = new EditionPlace(path.id);
	ask.mockResolvedValueOnce(stored(0));
	await place.load();
});

afterEach(() => {
	place.close();
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe('an edition place', () => {
	it('does not save on open and waits for the last move', async () => {
		await advance(2_000);
		expect(saves()).toEqual([]);
		place.move(position('first'));
		await advance(1_000);
		place.move(position('second'));
		await advance(1_499);
		expect(saves()).toEqual([]);

		ask.mockResolvedValueOnce(stored(1, 'second'));
		await advance(1);
		expect(saves()).toEqual([{ ...position('second'), baseVersion: 0 }]);
	});

	it('saves one at a time and sends the newest queued move', async () => {
		const finish = pendingSave();
		place.move(position('first'));
		await advance(1_500);
		place.move(position('second'));
		place.move(position('third'));
		await advance(2_000);
		expect(saves()).toHaveLength(1);

		ask.mockResolvedValueOnce(stored(2, 'third'));
		finish(stored(1, 'first'));
		await advance(0);
		expect(saves()).toEqual([
			{ ...position('first'), baseVersion: 0 },
			{ ...position('third'), baseVersion: 1 }
		]);
	});

	it('flushes when hidden, and sends the next version on pagehide while a save is out', async () => {
		const first = pendingSave();
		place.move(position('first'));
		page.visibilityState = 'hidden';
		page.dispatchEvent(new Event('visibilitychange'));
		expect(saves()).toEqual([{ ...position('first'), baseVersion: 0 }]);

		const second = pendingSave();
		place.move(position('second'));
		windowEvents.dispatchEvent(new Event('pagehide'));
		expect(saves()[1]).toEqual({ ...position('second'), baseVersion: 1 });
		second(stored(2, 'second'));
		first(stored(1, 'first'));
		await advance(0);

		ask.mockResolvedValueOnce(stored(3, 'third'));
		place.move(position('third'));
		place.flush();
		expect(saves()[2]).toEqual({ ...position('third'), baseVersion: 2 });
	});

	it.each(['theirs', 'mine'] as const)('stops for a conflict and accepts %s', async (choice) => {
		ask.mockRejectedValueOnce(newer).mockResolvedValueOnce(stored(4, 'theirs'));
		place.move(position('mine'));
		await advance(1_500);
		expect(ask.mock.calls.filter(([name]) => name === 'getProgress')).toHaveLength(2);
		expect(place.newer).toEqual(stored(4, 'theirs'));
		place.move(position('latest'));
		await advance(60_000);
		expect(saves()).toHaveLength(1);

		if (choice === 'theirs') {
			expect(place.choose(choice)).toEqual(stored(4, 'theirs'));
			place.move(position('later'));
			ask.mockResolvedValueOnce(stored(5, 'later'));
			await advance(1_500);
			expect(saves()[1]).toEqual({ ...position('later'), baseVersion: 4 });
		} else {
			ask.mockResolvedValueOnce(stored(5, 'latest'));
			place.choose(choice);
			expect(saves()[1]).toEqual({ ...position('latest'), baseVersion: 4 });
		}

		expect(place.newer).toBeUndefined();
	});

	it('keeps the latest move at 5, 15, 30 and then 60 second retry intervals', async () => {
		ask.mockRejectedValue(noAnswer);
		place.move(position('first'));
		await advance(1_500);
		expect(place.waiting).toBe(false);

		place.move(position('latest'));
		for (const [index, delay] of [5_000, 15_000, 30_000, 60_000, 60_000].entries()) {
			await advance(delay - 1);
			expect(saves()).toHaveLength(index + 1);
			await advance(1);
			expect(saves()).toHaveLength(index + 2);
			expect(saves().at(-1)).toEqual({ ...position('latest'), baseVersion: 0 });
			expect(place.waiting).toBe(true);
		}

		ask.mockResolvedValueOnce(stored(1, 'latest'));
		windowEvents.dispatchEvent(new Event('online'));
		await advance(0);
		expect(saves()).toHaveLength(7);
		expect(place.waiting).toBe(false);
	});

	it('offers a higher version on visibility and can keep the open place', async () => {
		ask.mockResolvedValueOnce(stored(2, 'theirs'));
		page.dispatchEvent(new Event('visibilitychange'));
		await advance(0);
		expect(place.newer).toEqual(stored(2, 'theirs'));
		expect(saves()).toEqual([]);

		ask.mockResolvedValueOnce(stored(3, 'here'));
		place.choose('mine', position('here'));
		expect(saves()).toEqual([{ ...position('here'), baseVersion: 2 }]);
	});

	it('sends a move that is still waiting when closed', async () => {
		ask.mockResolvedValueOnce(stored(1, 'waiting'));
		place.move(position('waiting'));
		place.close();
		await advance(1_500);
		expect(saves()).toEqual([{ ...position('waiting'), baseVersion: 0 }]);
	});

	it('knows its own save again when only the answer was lost', async () => {
		ask.mockRejectedValueOnce(noAnswer);
		place.move(position('first'));
		await advance(1_500);
		// The save had arrived. The next try is refused, and the server shows the place of this very device.
		ask.mockRejectedValueOnce(newer).mockResolvedValueOnce(stored(1, 'first')).mockResolvedValueOnce(stored(2, 'first'));
		await advance(5_000);
		expect(place.newer).toBeUndefined();
		expect(saves().at(-1)).toEqual({ ...position('first'), baseVersion: 1 });
	});

	it('surfaces another problem and stops its listeners, timer, and late answers on close', async () => {
		const problem = new Problem('not-found', 404, '');
		ask.mockRejectedValueOnce(problem);
		place.move(position('first'));
		await advance(1_500);
		expect(place.problem).toBe(problem);
		place.close();
		expect(place.problem).toBeUndefined();

		place = new EditionPlace(path.id);
		ask.mockResolvedValueOnce(stored(0));
		await place.load();
		const finish = pendingSave();
		place.move(position('first'));
		await advance(1_500);
		place.move(position('waiting'));
		ask.mockResolvedValueOnce(stored(2, 'waiting'));
		place.close();
		finish(stored(1, 'first'));
		page.dispatchEvent(new Event('visibilitychange'));
		windowEvents.dispatchEvent(new Event('online'));
		windowEvents.dispatchEvent(new Event('pagehide'));
		await advance(60_000);
		expect(saves().slice(1)).toEqual([{ ...position('first'), baseVersion: 0 }, { ...position('waiting'), baseVersion: 1 }]);
		expect(ask.mock.calls.filter(([name]) => name === 'getProgress')).toHaveLength(2);
	});
});
