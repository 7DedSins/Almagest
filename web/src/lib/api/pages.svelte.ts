import { Problem } from '#lib/api/client.js';
import type { ShelfPlace, Source } from '#lib/api/types.js';

export type PageQuestion<Item> = (request: { after?: string; limit: number; signal: AbortSignal }) =>
	Promise<{ items: Item[]; next: string | null; sources: Source[]; place?: ShelfPlace | null }>;

// Pages is a list that grows while somebody scrolls. The server gives it in pieces, each beginning after the last item of the one before.
export class Pages<Item extends { id: string }> {
	items = $state.raw<Item[]>([]);
	sources = $state.raw<Source[]>([]);
	place = $state.raw<ShelfPlace | null>(null);
	busy = $state(false);
	problem = $state.raw<Problem>();
	// True when the first page is there, and true when there are no more pages.
	started = $state(false);
	ended = $state(false);
	// The number in live.version for which this list was read. ShelfList compares them.
	version = 0;

	#next: string | null = null;
	#request: AbortController | undefined;
	#question: PageQuestion<Item>;
	#size: number;
	// After a failed again(), "Try again" must ask for the whole list and not for the next page.
	#refreshFailed = false;

	constructor(question: PageQuestion<Item>, size = 60) {
		this.#question = question;
		this.#size = size;
	}

	// more reads the next page. The end of the list and the button can both call it at the same moment.
	async more(): Promise<void> {
		if (this.busy) {
			return;
		}

		if (this.#refreshFailed) {
			await this.again();
		} else if (!this.ended) {
			await this.#read(false);
		}
	}

	// again reads anew as many items as there are now, so a person who has scrolled down stays at the same place.
	async again(): Promise<void> {
		await this.#read(true);
	}

	async #read(fromStart: boolean): Promise<void> {
		this.#request?.abort();
		const request = new AbortController();
		this.#request = request;
		this.busy = true;

		const wanted = fromStart ? this.items.length : 0;
		// With 300 items on the page, three questions for 100 are enough. The server gives no more than 100 at once.
		const limit = Math.min(100, Math.max(this.#size, wanted));
		const items = fromStart ? [] : [...this.items];
		const seen = new Set(items.map(({ id }) => id));
		let after = fromStart ? null : this.#next;
		let sources: Source[];
		let place: ShelfPlace | null;

		try {
			do {
				const page = await this.#question({ after: after ?? undefined, limit, signal: request.signal });

				if (request.signal.aborted) {
					return;
				}

				// A series moves to the front when it gets a new book. It must not be on the page twice then.
				const fresh = page.items.filter(({ id }) => !seen.has(id));
				fresh.forEach(({ id }) => seen.add(id));
				items.push(...fresh);
				sources = page.sources;
				place = page.place ?? null;
				after = page.next;
			} while (after !== null && items.length < wanted);
		} catch (error) {
			if (request.signal.aborted) {
				return;
			}

			const problem = error instanceof Problem ? error : new Problem('no-answer', 0, '');

			// The last item is gone, so nobody knows where the next page begins.
			if (problem.kind === 'bad-cursor' && !fromStart) {
				await this.again();
				return;
			}

			this.problem = problem;
			this.#refreshFailed = fromStart;
			this.busy = false;
			return;
		}

		// Everything changes at once, so the page never shows half a list.
		this.items = items;
		this.sources = sources;
		this.place = place;
		this.#next = after;
		this.started = true;
		this.ended = after === null;
		this.problem = undefined;
		this.#refreshFailed = false;
		this.busy = false;
	}
}

// The lists that were on the screen, by their addresses. So going back from a book shows the same place at once.
const kept = new Map<string, unknown>();

export function keepPages<Item extends { id: string }>(address: string, make: () => Pages<Item>): Pages<Item> {
	const pages = (kept.get(address) as Pages<Item> | undefined) ?? make();
	// A Map remembers the order. Deleting first puts this address at the end, behind all others.
	kept.delete(address);
	kept.set(address, pages);

	for (const oldest of kept.keys()) {
		if (kept.size <= 10) {
			break;
		}

		kept.delete(oldest);
	}

	return pages;
}

// After a sign-out, nothing of this person may be left on the page.
export function forgetPages(): void {
	kept.clear();
}
