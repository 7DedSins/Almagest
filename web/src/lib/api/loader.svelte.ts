import { onDestroy } from 'svelte';
import { Problem } from './client';
import { live } from './live.svelte';

type Question<T> = (signal: AbortSignal) => Promise<T>;

// Loader asks the server one question, as often as needed, and keeps the last good answer.
export class Loader<T> {
	data = $state.raw<T | undefined>(undefined);
	problem = $state.raw<Problem | undefined>(undefined);
	busy = $state(false);

	// The question that is on its way now. A newer one cancels it.
	#request: AbortController | undefined;
	#question: Question<T>;

	constructor(question: Question<T>) {
		this.#question = question;
	}

	async run(): Promise<void> {
		this.#request?.abort();
		const request = new AbortController();
		this.#request = request;
		this.busy = true;

		try {
			const data = await this.#question(request.signal);

			// An old answer can come after a newer question. It must not replace what the page shows.
			if (request.signal.aborted) {
				return;
			}

			this.data = data;
			this.problem = undefined;
		} catch (error) {
			if (request.signal.aborted) {
				return;
			}

			// data stays. An empty page would look like an empty library.
			this.problem = error instanceof Problem ? error : new Problem('no-answer', 0, '');
		}

		this.busy = false;
	}

	stop(): void {
		this.#request?.abort();
	}
}

// load is for components: it asks at the start, and again when the server says that something changed.
// What the question reads before its first await counts too, for example the id in the address of the page.
export function load<T>(question: Question<T>): Loader<T> {
	const loader = new Loader(question);

	$effect(() => {
		// Reading the number is enough. Svelte runs this function again when it changes.
		void live.version;
		void loader.run();
	});

	onDestroy(() => loader.stop());

	return loader;
}
