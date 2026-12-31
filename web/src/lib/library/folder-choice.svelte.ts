import { ask, Problem } from '../api/client';
import type { FolderList } from '../api/types';

// FolderChoice lets the owner look around on the server and make a library from a folder. AddLibrary.svelte draws it.
export class FolderChoice {
	// The folder that is open now, for example /library/Novels with the folders in it.
	list = $state.raw<FolderList | undefined>(undefined);
	problem = $state<Problem | undefined>(undefined);
	busy = $state(false);
	// True when the server has no /library. In a new container nobody has connected a folder with books yet.
	nothingConnected = $state(false);

	#name = $state('');
	#namedByHand = false;
	// How many folders are allowed. Most people have one, and then the list of them would be a question without a choice.
	#rootCount = $state(0);
	// Counts the questions, so an answer that comes late can be recognised.
	#request = 0;
	#saving = false;

	get name(): string {
		return this.#name;
	}

	set name(name: string) {
		this.#namedByHand = true;
		this.#name = name;
	}

	get canGoUp(): boolean {
		return !!this.list?.path && (!!this.list.parent || this.#rootCount > 1);
	}

	get canUse(): boolean {
		return !!this.list?.path && !this.nothingConnected && !this.busy && this.name.trim() !== '';
	}

	start(): Promise<void> {
		return this.#browse('', true);
	}

	open(path: string): Promise<void> {
		return this.#browse(path, false);
	}

	async up(): Promise<void> {
		if (this.canGoUp && this.list) {
			await this.open(this.list.parent);
		}
	}

	async #browse(path: string, firstVisit: boolean): Promise<void> {
		if (this.#saving) {
			return;
		}

		const request = ++this.#request;
		this.busy = true;
		this.problem = undefined;
		let openingOnlyRoot = false;

		try {
			let list = await ask('listFolders', { body: { path } });

			if (request !== this.#request) {
				return;
			}

			if (list.path === '') {
				this.#rootCount = list.folders.length;

				// With one allowed folder there is nothing to choose on the first list.
				if (firstVisit && list.folders.length === 1) {
					openingOnlyRoot = true;
					list = await ask('listFolders', { body: { path: list.folders[0].path } });
				}
			}

			if (request !== this.#request) {
				return;
			}

			this.list = list;
			this.nothingConnected = list.path === '' && list.folders.length === 0;

			if (!this.#namedByHand) {
				// The server can run on Windows or on a system that uses slashes.
				const separator = list.path.includes('/') ? '/' : '\\';
				this.#name = list.parent ? list.path.slice(list.path.lastIndexOf(separator) + 1) : 'My books';
			}
		} catch (error) {
			if (request !== this.#request) {
				return;
			}

			if (openingOnlyRoot && error instanceof Problem && error.kind === 'folder-missing') {
				this.nothingConnected = true;
				this.list = undefined;
			} else {
				this.problem = error instanceof Problem ? error : new Problem('no-answer', 0, '');
			}
		} finally {
			if (request === this.#request) {
				this.busy = false;
			}
		}
	}

	async use(): Promise<boolean> {
		if (!this.canUse || !this.list) {
			return false;
		}

		const path = this.list.path;
		const name = this.name.trim();
		this.#saving = true;
		this.busy = true;
		this.problem = undefined;

		try {
			const library = await ask('addLibrary', { body: { name, kind: 'EBOOK', path } });

			try {
				await ask('startScan', { body: { id: library.id } });
			} catch {
				// The library exists. Its owner can start the scan from Home.
			}

			return true;
		} catch (error) {
			this.problem = error instanceof Problem ? error : new Problem('no-answer', 0, '');

			return false;
		} finally {
			this.#saving = false;
			this.busy = false;
		}
	}
}
