import { ask, noticeSignIn, Problem, readProblem } from '#lib/api/client.js';
import type { BookParts } from '#lib/api/types.js';
import { waitForCopy } from './copy.js';

const optional = new Set(['not-found', 'book-too-large', 'book-broken', 'book-unsupported']);

export function decodeText(bytes: ArrayBuffer, css: boolean): string {
	const start = new Uint8Array(bytes, 0, Math.min(bytes.byteLength, 3));
	let encoding: string | undefined;

	if (start[0] === 0xff && start[1] === 0xfe) encoding = 'utf-16le';
	else if (start[0] === 0xfe && start[1] === 0xff) encoding = 'utf-16be';
	else if (start[0] === 0xef && start[1] === 0xbb && start[2] === 0xbf) encoding = 'utf-8';
	else {
		// Encoding declarations use ASCII, even when the rest of the part uses Windows-1252.
		const prefix = new TextDecoder().decode(bytes);
		encoding = (css
			? /^\s*@charset\s+["']([^"']+)["']/i
			: /^\s*<\?xml\b[^>]*?\bencoding\s*=\s*["']([^"']+)["']/i).exec(prefix)?.[1];

		// An old page without that line says it in <meta charset="windows-1252">. It counts only when the text is no good UTF-8.
		if (!encoding && !css && prefix.includes('\ufffd')) {
			encoding = /<meta\b[^>]*?\bcharset\s*=\s*["']?([\w-]+)/i.exec(prefix)?.[1];
		}

		if (!encoding) return prefix.replace(/^[\s\uFEFF]+(?=<\?xml\b)/, '');
	}

	let decoder: TextDecoder;

	try {
		decoder = new TextDecoder(encoding);
	} catch {
		decoder = new TextDecoder();
	}

	return decoder.decode(bytes).replace(/^[\s\uFEFF]+(?=<\?xml\b)/, '');
}

export class Parts {
	#exact = new Map<string, number>();
	#normal = new Map<string, number>();
	#folded = new Map<string, number | null>();
	#inFlight = new Map<number, Promise<ArrayBuffer>>();
	#active = 0;
	#waiting: (() => void)[] = [];
	#copy?: Promise<void>;
	#copyVersion = 0;

	private constructor(readonly id: string, readonly index: BookParts, readonly signal: AbortSignal) {
		index.parts.forEach(({ name }, number) => this.#exact.set(name, number));
		for (const [name, number] of this.#exact) {
			const normal = name.normalize('NFC');
			const folded = normal.toLowerCase();
			const previous = this.#normal.get(normal);
			this.#normal.set(normal, Math.max(previous ?? -1, number));

			if (previous !== undefined) {
				if (this.#folded.get(folded) === previous) this.#folded.set(folded, Math.max(previous, number));
			} else {
				this.#folded.set(folded, this.#folded.has(folded) ? null : number);
			}
		}
	}

	static async open(id: string, signal: AbortSignal): Promise<Parts> {
		const request = { path: { id } };
		let index: BookParts;

		try {
			index = await ask('getParts', request, signal);
		} catch (error) {
			if (!(error instanceof Problem) || error.kind !== 'copy-needed') throw error;
			await waitForCopy(id, { signal });
			index = await ask('getParts', request, signal);
		}

		return new Parts(id, index, signal);
	}

	#number(name: string): number | null {
		const normal = name.normalize('NFC');
		return this.#exact.get(name) ?? this.#normal.get(normal) ?? this.#folded.get(normal.toLowerCase()) ?? null;
	}

	has(name: string): boolean {
		return this.#number(name) !== null;
	}

	size(name: string): number {
		const number = this.#number(name);
		return number === null ? 0 : this.index.parts[number].size;
	}

	async #fetch(number: number): Promise<ArrayBuffer> {
		const { signal } = this;
		let response: Response | undefined;

		try {
			signal.throwIfAborted();
			const address = '/api/v1/files/{id}/parts/{version}/{number}'
				.replace('{id}', encodeURIComponent(this.id))
				.replace('{version}', encodeURIComponent(this.index.version))
				.replace('{number}', String(number));
			response = await fetch(address, { signal, credentials: 'same-origin', cache: 'no-store' });
			const type = response.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase();

			if (response.ok && type === 'application/octet-stream') return await response.arrayBuffer();

			throw !response.ok && type === 'application/problem+json'
				? readProblem(response, await response.json())
				: new Problem('no-answer', response.status, '');
		} catch (error) {
			signal.throwIfAborted();
			const problem = error instanceof Problem ? error : new Problem('no-answer', response?.status ?? 0, '');
			noticeSignIn(problem);
			throw problem;
		}
	}

	async #read(number: number): Promise<ArrayBuffer> {
		const { signal } = this;
		signal.throwIfAborted();

		if (this.#active === 6) {
			await new Promise<void>((resolve, reject) => {
				const enter = () => {
					signal.removeEventListener('abort', abort);
					resolve();
				};
				const abort = () => {
					this.#waiting = this.#waiting.filter((waiting) => waiting !== enter);
					reject(signal.reason);
				};
				this.#waiting.push(enter);
				signal.addEventListener('abort', abort, { once: true });
			});
		} else {
			this.#active++;
		}

		try {
			const version = this.#copyVersion;

			try {
				return await this.#fetch(number);
			} catch (error) {
				if (!(error instanceof Problem) || error.kind !== 'copy-needed') throw error;

				if (version === this.#copyVersion) {
					this.#copy ??= waitForCopy(this.id, { signal: this.signal }).then(() => {
						this.#copyVersion++;
					}).finally(() => { this.#copy = undefined; });
					await this.#copy;
				}

				return this.#fetch(number);
			}
		} finally {
			// A waiting request inherits this slot. Otherwise it becomes free.
			const next = this.#waiting.shift();
			if (next) next();
			else this.#active--;
		}
	}

	async #bytes(name: string, mayOmit: boolean): Promise<ArrayBuffer | null> {
		this.signal.throwIfAborted();
		const number = this.#number(name);
		if (number === null) return null;
		let bytes = this.#inFlight.get(number);

		if (!bytes) {
			bytes = this.#read(number).finally(() => this.#inFlight.delete(number));
			this.#inFlight.set(number, bytes);
		}

		try {
			return await bytes;
		} catch (error) {
			if (mayOmit && error instanceof Problem && optional.has(error.kind)) return null;
			throw error;
		}
	}

	async text(name: string, css = /\.css$/i.test(name)): Promise<string | null> {
		const bytes = await this.#bytes(name, css);
		return bytes === null ? null : decodeText(bytes, css);
	}

	async blob(name: string, type?: string): Promise<Blob | null> {
		const bytes = await this.#bytes(name, true);
		return bytes === null ? null : new Blob([bytes], { type });
	}
}
