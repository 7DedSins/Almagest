import { expect, it, vi } from 'vitest';
import { Problem } from '../src/lib/api/client';
import { Loader } from '../src/lib/api/loader.svelte';

// A promise that the test ends when it wants to.
function later<T>() {
	let give!: (value: T) => void;
	let fail!: (reason: unknown) => void;
	const promise = new Promise<T>((resolve, reject) => ([give, fail] = [resolve, reject]));

	return { promise, give, fail };
}

it('gives the data', async () => {
	const loader = new Loader(async () => 'books');
	expect(loader.busy).toBe(false);
	const run = loader.run();
	expect(loader.busy).toBe(true);
	await run;
	expect(loader).toMatchObject({ data: 'books', problem: undefined, busy: false });
});

// The books stay on the screen when the server is off for a moment. An empty page would look like an empty library.
it('keeps the old data when asking again fails', async () => {
	const question = vi.fn<() => Promise<string>>().mockResolvedValueOnce('books').mockRejectedValueOnce(new Problem('no-answer', 0, ''));
	const loader = new Loader(question);
	await loader.run();
	await loader.run();
	expect(loader.data).toBe('books');
	expect(loader.problem?.kind).toBe('no-answer');
	question.mockResolvedValueOnce('more books');
	await loader.run();
	expect(loader).toMatchObject({ data: 'more books', problem: undefined });
});

it('shows only the answer to the last question', async () => {
	const [first, second] = [later<string>(), later<string>()];
	const signals: AbortSignal[] = [];
	const answers = [first.promise, second.promise];
	const loader = new Loader((signal) => {
		signals.push(signal);

		return answers[signals.length - 1];
	});
	const runs = [loader.run(), loader.run()];
	expect(signals[0].aborted).toBe(true);
	expect(signals[1].aborted).toBe(false);
	second.give('new');
	await runs[1];
	first.give('old');
	await runs[0];
	expect(loader).toMatchObject({ data: 'new', busy: false });
});

it('does not take an old mistake for a new one', async () => {
	const [first, second] = [later<string>(), later<string>()];
	const answers = [first.promise, second.promise];
	const loader = new Loader(() => answers.shift()!);
	const runs = [loader.run(), loader.run()];
	first.fail(new DOMException('stopped', 'AbortError'));
	await runs[0];
	expect(loader).toMatchObject({ problem: undefined, busy: true });
	second.give('new');
	await runs[1];
	expect(loader.data).toBe('new');
});

it('stops when the page is left', async () => {
	const answer = later<string>();
	let signal: AbortSignal | undefined;
	const loader = new Loader((given) => {
		signal = given;

		return answer.promise;
	});
	const run = loader.run();
	loader.stop();
	expect(signal?.aborted).toBe(true);
	answer.give('too late');
	await run;
	expect(loader.data).toBeUndefined();
});

it('turns every mistake into a problem', async () => {
	const loader = new Loader(async () => {
		throw new TypeError('x is not a function');
	});
	await loader.run();
	expect(loader.problem).toBeInstanceOf(Problem);
});
