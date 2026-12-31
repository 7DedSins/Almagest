import { ask } from '#lib/api/client.js';
import { Loader } from '#lib/api/loader.svelte.js';

const makeLoader = () => new Loader(async (signal) => (await ask('listLibraries', undefined, signal)).items);

// Libraries has the libraries for the whole page: menu, notices and home need them at the same time, and one question is enough.
class Libraries {
	#loader = $state.raw(makeLoader());

	// undefined until the first answer is there. That is not the same as an empty list.
	get list() {
		return this.#loader.data;
	}

	get problem() {
		return this.#loader.problem;
	}

	get busy() {
		return this.#loader.busy;
	}

	refresh(): Promise<void> {
		return this.#loader.run();
	}

	forget(): void {
		this.#loader.stop();
		this.#loader = makeLoader();
	}

	nameOf(id: string): string | undefined {
		return this.list?.find((library) => library.id === id)?.name;
	}
}

export const libraries = new Libraries();
