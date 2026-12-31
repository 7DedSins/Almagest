const names = ['celestial', 'amoled', 'parchment', 'system'] as const;

export type ThemeName = (typeof names)[number];

const storageKey = 'almagest-theme';

// Theme is the choice of colours in this browser. static/theme.js does the same before the first paint.
class Theme {
	name = $state<ThemeName>('celestial');
	// True while the device wants light pages. The browser keeps it up to date.
	#light: MediaQueryList | undefined;

	start(): void {
		this.#light = matchMedia('(prefers-color-scheme: light)');
		this.#light.addEventListener('change', () => this.#apply());

		try {
			const saved = localStorage.getItem(storageKey);
			// A name from an older version may be gone. find gives undefined then.
			this.name = names.find((name) => name === saved) ?? 'celestial';
		} catch {
			// Some browsers allow no saved data. Then the normal theme stays.
		}

		this.#apply();
	}

	choose(name: ThemeName): void {
		this.name = name;
		this.#apply();

		try {
			localStorage.setItem(storageKey, name);
		} catch {
			// The choice still works until the page is closed.
		}
	}

	#apply(): void {
		const device = this.#light?.matches ? 'parchment' : 'celestial';
		// contracts/tokens.css has a block of colours for each of these names.
		document.documentElement.dataset.theme = this.name === 'system' ? device : this.name;
	}
}

export const theme = new Theme();
