import { ask, Problem } from '#lib/api/client.js';
import type { Place } from '#lib/api/types.js';

export type ReadingPlace = { locator: Record<string, unknown>; totalProgression: number };

const retryTimes = [5_000, 15_000, 30_000, 60_000];

export class EditionPlace {
	newer = $state.raw<Place>();
	problem = $state.raw<unknown>();
	waiting = $state(false);
	#version = 0;
	#pending?: ReadingPlace;
	// What was sent last. When its answer got lost, the server has it all the same.
	#last?: string;
	#due = 0;
	#saving = 0;
	#sentVersion = 0;
	#sent?: Promise<void>;
	#check = false;
	#checking = false;
	#conflict = false;
	#failures = 0;
	#retryAt = 0;
	#timer?: ReturnType<typeof setTimeout>;
	#lifetime = new AbortController();

	constructor(readonly id: string, readonly saved?: () => void) {}

	async load(): Promise<Place> {
		const signal = this.#lifetime.signal;
		const place = await ask('getProgress', { path: { id: this.id } }, signal);
		signal.throwIfAborted();
		this.#version = place.version;
		document.addEventListener('visibilitychange', this.#visibility, { signal });
		window.addEventListener('pagehide', this.flush, { signal });
		window.addEventListener('online', this.#online, { signal });
		return place;
	}

	move(place: ReadingPlace): void {
		if (this.#lifetime.signal.aborted) return;

		this.#pending = place;
		this.#due = Date.now() + 1_500;
		this.#run();
	}

	flush = (): Promise<void> | undefined => {
		if (this.#lifetime.signal.aborted) return;

		this.#due = 0;
		if (!this.#check) this.#retryAt = 0;

		if (this.#saving === 1 && this.#pending && !this.#check && !this.#conflict && !this.newer && !this.problem) {
			// When version 4 is on its way, the closing page sends the latest place based on version 4.
			this.#sent = this.#save(this.#sentVersion);
		} else {
			this.#run();
		}

		return this.#sent;
	};

	choose(choice: 'theirs' | 'mine', here?: ReadingPlace): Place | undefined {
		const newer = this.newer;
		if (!newer) return;

		this.#version = newer.version;
		this.newer = undefined;

		if (choice === 'theirs') {
			this.#pending = undefined;
			return newer;
		}

		this.#pending ??= here;
		this.flush();
	}

	close(): void {
		void this.flush();
		this.#lifetime.abort();
		clearTimeout(this.#timer);
		this.#pending = undefined;
		this.newer = undefined;
		this.problem = undefined;
		this.waiting = false;
	}

	#visibility = (): void => {
		if (document.visibilityState === 'hidden') {
			this.flush();
		} else {
			this.#check = true;
			this.#run();
		}
	};

	#online = (): void => {
		this.#retryAt = 0;
		this.#run();
	};

	#run(): void {
		clearTimeout(this.#timer);
		if (this.#lifetime.signal.aborted || this.#saving || this.#checking || this.newer || this.problem) return;
		if (!this.#check && !this.#pending) return;

		const due = Math.max(this.#retryAt, this.#check ? 0 : this.#due);
		if (due > Date.now()) {
			this.#timer = setTimeout(() => this.#run(), due - Date.now());
		} else if (this.#check) {
			void this.#refresh();
		} else {
			this.#sent = this.#save(this.#version);
		}
	}

	async #save(baseVersion: number): Promise<void> {
		const place = this.#pending;
		if (!place) return;

		this.#pending = undefined;
		this.#last = JSON.stringify(place.locator);
		this.#saving++;
		const version = baseVersion + 1;
		this.#sentVersion = version;

		try {
			// This keepalive request can finish after close. Its answer is ignored once the reader is gone.
			const saved = await ask('saveProgress', { path: { id: this.id }, body: { ...place, baseVersion } });
			if (this.#lifetime.signal.aborted) return;

			this.#version = Math.max(this.#version, saved.version);
			if (version === this.#sentVersion) {
				this.#recovered();
				this.saved?.();
			}
		} catch (error) {
			if (this.#lifetime.signal.aborted || version !== this.#sentVersion) return;

			this.#pending ??= place;
			if (error instanceof Problem && error.kind === 'newer-place') {
				this.#check = true;
				this.#conflict = true;
				this.#retryAt = 0;
			} else {
				this.#failed(error);
			}
		} finally {
			this.#saving--;
			this.#run();
		}
	}

	async #refresh(): Promise<void> {
		this.#checking = true;
		const signal = this.#lifetime.signal;

		try {
			const place = await ask('getProgress', { path: { id: this.id } }, signal);
			if (signal.aborted) return;

			this.#check = false;
			const ours = place.version > this.#version && this.#last !== undefined && JSON.stringify(place.locator) === this.#last;

			if (place.version > this.#version && !ours) {
				this.newer = place;
				this.#recovered();
			} else if (ours || this.#conflict) {
				// Nobody else has moved. Our own save has arrived although its answer did not, or the one before it never arrived.
				this.#version = place.version;
				this.#recovered();
				if (ours) this.saved?.();
			} else if (!this.#pending) {
				this.#recovered();
			} else {
				this.#retryAt = 0;
			}

			this.#conflict = false;
		} catch (error) {
			if (!signal.aborted) this.#failed(error);
		} finally {
			this.#checking = false;
			this.#run();
		}
	}

	#failed(error: unknown): void {
		// 500 is a mistake of the server, for example a full disk. It can pass too.
		if (error instanceof Problem && (error.kind === 'no-answer' || error.status >= 500)) {
			const delay = retryTimes[Math.min(this.#failures, retryTimes.length - 1)];
			this.#retryAt = Date.now() + delay;
			this.#failures++;
			this.waiting = !!this.#pending && this.#failures >= 2;
		} else {
			this.problem = error;
		}
	}

	#recovered(): void {
		this.#failures = 0;
		this.#retryAt = 0;
		this.waiting = false;
	}
}
