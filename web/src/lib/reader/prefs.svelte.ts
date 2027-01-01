export type Preferences = {
	paper: 'paper' | 'sepia' | 'dusk' | 'black';
	font: 'book' | 'literata' | 'atkinson' | 'dyslexic';
	size: number;
	lines: number;
	margins: number;
	flow: 'pages' | 'scroll';
};

const key = 'almagest-reading';

export function readingDefaults(parchment: boolean): Preferences {
	return { paper: parchment ? 'sepia' : 'dusk', font: 'book', size: 100, lines: 0, margins: 2, flow: 'pages' };
}

export function readPreferences(value: unknown, parchment: boolean): Preferences {
	const normal = readingDefaults(parchment);
	if (!value || typeof value !== 'object') return normal;
	const saved = value as Partial<Preferences>;
	const { paper, font, size, lines, margins, flow } = saved;

	return {
		paper: paper === 'paper' || paper === 'sepia' || paper === 'dusk' || paper === 'black' ? paper : normal.paper,
		font: font === 'book' || font === 'literata' || font === 'atkinson' || font === 'dyslexic' ? font : normal.font,
		size: typeof size === 'number' && size >= 70 && size <= 200 && size % 10 === 0 ? size : normal.size,
		lines: typeof lines === 'number' && lines >= 1.2 && lines <= 2.2 && Math.abs(lines * 10 - Math.round(lines * 10)) < 1e-6 ? lines : normal.lines,
		margins: typeof margins === 'number' && margins >= 0 && margins <= 4 && Number.isInteger(margins) ? margins : normal.margins,
		flow: flow === 'pages' || flow === 'scroll' ? flow : normal.flow
	};
}

class ReadingPreferences {
	value = $state.raw(readingDefaults(false));

	start(): void {
		const parchment = document.documentElement.dataset.theme === 'parchment';

		try {
			this.value = readPreferences(JSON.parse(localStorage.getItem(key) ?? 'null'), parchment);
		} catch {
			this.value = readingDefaults(parchment);
		}
	}

	choose(change: Partial<Preferences>): void {
		this.value = { ...this.value, ...change };

		try {
			localStorage.setItem(key, JSON.stringify(this.value));
		} catch {
			// The choices still work for this visit.
		}
	}

	reset(): void {
		this.choose(readingDefaults(document.documentElement.dataset.theme === 'parchment'));
	}
}

export const reading = new ReadingPreferences();
