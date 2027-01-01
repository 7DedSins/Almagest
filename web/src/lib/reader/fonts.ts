import literataExtendedNormal from './fonts/literata-latin-ext-wght-normal.woff2?url';
import literataExtendedItalic from './fonts/literata-latin-ext-wght-italic.woff2?url';
import literataLatinNormal from './fonts/literata-latin-wght-normal.woff2?url';
import literataLatinItalic from './fonts/literata-latin-wght-italic.woff2?url';
import atkinsonExtendedNormal from './fonts/atkinson-hyperlegible-next-latin-ext-wght-normal.woff2?url';
import atkinsonExtendedItalic from './fonts/atkinson-hyperlegible-next-latin-ext-wght-italic.woff2?url';
import atkinsonLatinNormal from './fonts/atkinson-hyperlegible-next-latin-wght-normal.woff2?url';
import atkinsonLatinItalic from './fonts/atkinson-hyperlegible-next-latin-wght-italic.woff2?url';
import dyslexicRegular from './fonts/opendyslexic-latin-400-normal.woff2?url';
import dyslexicItalic from './fonts/opendyslexic-latin-400-italic.woff2?url';
import dyslexicBold from './fonts/opendyslexic-latin-700-normal.woff2?url';
import dyslexicBoldItalic from './fonts/opendyslexic-latin-700-italic.woff2?url';

import type { FontAddress } from './styles.js';
import type { Preferences } from './prefs.svelte.js';

const extended = 'U+D, U+20, U+A0, U+100-107, U+10A-11B, U+11E-123, U+126-130, U+132-133, U+136-137, U+139-148, U+14A-151, U+154-15B, U+15E-165, U+168-17E, U+18F, U+192, U+1FC-1FD, U+218-21B, U+237, U+259, U+2C7, U+2DD, U+300-301, U+303-304, U+308, U+1E80-1E85, U+1E9E, U+1EF2-1EF3, U+1EF8-1EF9, U+2020, U+20A8, U+20B9-20BA, U+20BD, U+2113';
const latin = 'U+D, U+20-7E, U+A0-AC, U+AE-FF, U+131, U+152-153, U+2C6, U+2DA, U+2DC, U+300-301, U+303-304, U+308, U+2013-2014, U+2018-201A, U+201C-201E, U+2022, U+2026, U+2039-203A, U+2044, U+20AC, U+2122, U+2191, U+2193, U+2212, U+2215';

const faces = {
	literata: [
		{ source: literataExtendedNormal, weight: '100 900', style: 'normal', range: extended },
		{ source: literataExtendedItalic, weight: '100 900', style: 'italic', range: extended },
		{ source: literataLatinNormal, weight: '100 900', style: 'normal', range: latin },
		{ source: literataLatinItalic, weight: '100 900', style: 'italic', range: latin }
	],
	atkinson: [
		{ source: atkinsonExtendedNormal, weight: '200 800', style: 'normal', range: extended },
		{ source: atkinsonExtendedItalic, weight: '200 800', style: 'italic', range: extended },
		{ source: atkinsonLatinNormal, weight: '200 800', style: 'normal', range: latin },
		{ source: atkinsonLatinItalic, weight: '200 800', style: 'italic', range: latin }
	],
	dyslexic: [
		{ source: dyslexicRegular, weight: '400', style: 'normal', range: latin },
		{ source: dyslexicItalic, weight: '400', style: 'italic', range: latin },
		{ source: dyslexicBold, weight: '700', style: 'normal', range: latin },
		{ source: dyslexicBoldItalic, weight: '700', style: 'italic', range: latin }
	]
};

export class ReaderFonts {
	#fonts = new Map<Preferences['font'], Promise<FontAddress[]>>();
	#addresses = new Set<string>();

	load(font: Preferences['font'], signal: AbortSignal): Promise<FontAddress[]> {
		if (font === 'book') return Promise.resolve([]);
		let pending = this.#fonts.get(font);

		if (!pending) {
			pending = Promise.all(faces[font].map(async ({ source, ...face }) => {
				const response = await fetch(source, { signal });
				if (!response.ok) throw new Error('The reading font could not be loaded.');
				const blob = await response.blob();
				signal.throwIfAborted();
				const url = URL.createObjectURL(blob);
				this.#addresses.add(url);
				return { ...face, url };
			}));
			this.#fonts.set(font, pending);
		}

		return pending;
	}

	close(): void {
		for (const url of this.#addresses) URL.revokeObjectURL(url);
		this.#addresses.clear();
		this.#fonts.clear();
	}
}
