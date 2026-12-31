import { ask, Problem } from '#lib/api/client.js';
import type { SearchResult } from '#lib/api/types.js';

// Search asks while somebody types. The words stand in the body of a request, and never in an address, in the log or in the storage of the browser.
export class Search {
	// The server gives the best results first, and never more than this.
	static readonly limit = 50;

	text = $state('');
	result = $state.raw<SearchResult>();
	// The words that result belongs to. While somebody types on, text is newer.
	found = $state('');
	problem = $state.raw<Problem>();
	busy = $state(false);
	// The number in live.version for which these results were read.
	version = 0;

	#timer: ReturnType<typeof setTimeout> | undefined;
	#request: AbortController | undefined;

	// type is called for every letter.
	type(text: string): void {
		const previous = this.text.trim();
		const words = text.trim();
		this.text = text;

		if (words === previous) {
			return;
		}

		this.#stop();
		this.problem = undefined;

		if (!words) {
			this.result = undefined;
			this.found = '';
		} else if (words !== this.found) {
			// Five quick letters are one question and not five.
			this.#timer = setTimeout(() => void this.now(), 250);
		}
	}

	// now is for the Enter key and for "Try again".
	async now(): Promise<void> {
		const text = this.text.trim();

		if (text && !this.busy && (text !== this.found || this.problem)) {
			await this.#read(text);
		}
	}

	// again is for a change in the library.
	async again(): Promise<void> {
		const text = this.text.trim();

		if (text) {
			await this.#read(text);
		}
	}

	// forget is for a sign-out.
	forget(): void {
		this.#stop();
		this.text = '';
		this.result = undefined;
		this.found = '';
		this.problem = undefined;
	}

	#stop(): void {
		clearTimeout(this.#timer);
		this.#request?.abort();
		this.#request = undefined;
		this.busy = false;
	}

	async #read(text: string): Promise<void> {
		this.#stop();
		const request = new AbortController();
		this.#request = request;
		this.busy = true;
		this.problem = undefined;

		try {
			const result = await ask('searchCatalog', { body: { text, limit: Search.limit } }, request.signal);

			// The old answer can arrive even after its request was cancelled.
			if (!request.signal.aborted) {
				this.result = result;
				this.found = text;
			}
		} catch (error) {
			if (!request.signal.aborted) {
				this.problem = error instanceof Problem ? error : new Problem('no-answer', 0, '');
			}
		} finally {
			if (!request.signal.aborted) {
				this.#request = undefined;
				this.busy = false;
			}
		}
	}
}

// There is one for the whole page, so going back from a book shows the same words and results.
export const search = new Search();
