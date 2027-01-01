import { ask } from './client';
import type { ActiveScan } from './types';

// A scan of thousands of books changes the library every two seconds. Pages that ask again so often would never be still.
const changeInterval = 5_000;
// The server asks clients to wait 30 seconds when there are no free lines.
const retryDelay = 30_000;

// Live hears from the server when something changes. An event only says "ask again", so a lost one does no harm.
class Live {
	// Pages read this number. When it grows, they ask again for what they show.
	version = $state(0);
	scan = $state<ActiveScan | null>(null);

	#page: Document | undefined;
	#line: EventSource | undefined;
	#lineListeners: AbortController | undefined;
	#retry: ReturnType<typeof setTimeout> | undefined;
	#cooldown: ReturnType<typeof setTimeout> | undefined;
	#pendingChange = false;
	#firstResync = true;
	#initialChange = false;
	#initialWait: ReturnType<typeof setTimeout> | undefined;

	start(): void {
		if (this.#page) {
			return;
		}

		this.#page = document;
		this.#page.addEventListener('visibilitychange', this.#visibilityChanged);
		this.#initialWait = setTimeout(() => {
			this.#initialWait = undefined;

			if (this.#initialChange) {
				this.#initialChange = false;
				this.#changed();
			}
		}, changeInterval);
		this.#visibilityChanged();
	}

	stop(): void {
		this.#page?.removeEventListener('visibilitychange', this.#visibilityChanged);
		this.#page = undefined;
		this.#closeLine();
		clearTimeout(this.#retry);
		clearTimeout(this.#cooldown);
		this.#retry = undefined;
		this.#cooldown = undefined;
		this.#pendingChange = false;
		this.scan = null;
		clearTimeout(this.#initialWait);
		this.#initialWait = undefined;
		this.#initialChange = false;
		this.#firstResync = true;
	}

	#visibilityChanged = (): void => {
		// A browser has only six connections to one server over plain HTTP. Six hidden tabs would leave none for the seventh.
		if (this.#page?.visibilityState !== 'visible') {
			this.#closeLine();
			return;
		}

		if (this.#line || this.#retry !== undefined) {
			return;
		}

		const line = new EventSource('/api/v1/events');
		const listeners = new AbortController();
		const options = { signal: listeners.signal };
		this.#line = line;
		this.#lineListeners = listeners;

		for (const name of ['resync', 'library-changed', 'scan-started', 'scan-progress', 'scan-finished']) {
			line.addEventListener(name, (event) => this.#hear(event as MessageEvent<string>), options);
		}

		line.addEventListener('error', () => {
			// The browser reconnects on its own unless it has closed the line.
			if (line.readyState !== 2) {
				return;
			}

			this.#closeLine();
			this.#retry = setTimeout(() => {
				this.#retry = undefined;
				this.#changed();
				this.#visibilityChanged();
			}, retryDelay);

			// EventSource hides the HTTP status. This request tells the session about a 401.
			void ask('getCurrentSignIn').catch(() => {});
		}, options);
	};

	#closeLine(): void {
		this.#lineListeners?.abort();
		this.#lineListeners = undefined;
		this.#line?.close();
		this.#line = undefined;
	}

	#hear(event: MessageEvent<string>): void {
		let data: { running: ActiveScan | null };

		try {
			data = JSON.parse(event.data);
		} catch {
			return;
		}

		if (event.type === 'resync' || event.type === 'library-changed') {
			// After a break nobody knows whether the scan still runs. When it does, its progress comes within a second.
			if (event.type === 'resync') {
				this.scan = null;

				// The first snapshot may arrive while the first pictures are loading.
				// Keep its change until five seconds after start. Later snapshots use the normal change interval.
				if (this.#firstResync) {
					this.#firstResync = false;

					if (this.#initialWait !== undefined) {
						this.#initialChange = true;
						return;
					}
				}
			}

			this.#changed();
			return;
		}

		this.scan = data.running;
	}

	#changed(): void {
		if (this.#cooldown !== undefined) {
			this.#pendingChange = true;
			return;
		}

		this.version++;
		// Keep one update for all the changes that arrive during the wait.
		this.#cooldown = setTimeout(() => {
			this.#cooldown = undefined;

			if (this.#pendingChange) {
				this.#pendingChange = false;
				this.#changed();
			}
		}, changeInterval);
	}
}

export const live = new Live();
