import type { Library, Operations } from '#lib/api/types.js';
import { ask } from '#lib/api/client.js';
import { Loader } from '#lib/api/loader.svelte.js';

type Home = Operations['getHome']['answer'];

const makeLoader = (home: () => boolean) => new Loader(async (signal): Promise<{ items: Library[]; home?: Home }> => {
	if (home()) {
		const data = await ask('getHome', undefined, signal);
		return { items: data.libraries, home: data };
	}

	return ask('listLibraries', undefined, signal);
});

// Libraries has the libraries for the whole page: menu, notices and home need them at the same time, and one question is enough.
class Libraries {
	#atHome = false;
	#loader = $state.raw(makeLoader(() => this.#atHome));

	// undefined until the first answer is there. That is not the same as an empty list.
	get list() {
		return this.#loader.data?.items;
	}

	get home() {
		return this.#loader.data?.home;
	}

	get problem() {
		return this.#loader.problem;
	}

	get busy() {
		return this.#loader.busy;
	}

	refresh(atHome = this.#atHome): Promise<void> {
		this.#atHome = atHome;
		return this.#loader.run();
	}

	forget(): void {
		this.#loader.stop();
		this.#loader = makeLoader(() => this.#atHome);
	}

	nameOf(id: string): string | undefined {
		return this.list?.find((library) => library.id === id)?.name;
	}
}

export const libraries = new Libraries();
