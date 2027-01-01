import { describe, expect, it } from 'vitest';
import { drawn } from '../src/lib/books/drawn';
import tokens from '../../contracts/tokens.css?raw';

type Colours = Record<string, string>;

// "[data-theme='amoled'] { --bg: #000000; }" gives { bg: '#000000' }. Several blocks with the same selector are put together.
function valuesOf(selector: string): Colours {
	const values: Colours = {};

	// Without the comments, a sentence that names a role cannot be taken for one.
	for (const [, selectors, body] of tokens.replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
		if (!selectors.split(',').some((part) => part.trim() === selector)) {
			continue;
		}

		for (const [, name, value] of body.matchAll(/--([\w-]+):\s*([^;]+);/g)) {
			values[name] = value.trim();
		}
	}

	return values;
}

// "linear-gradient(180deg, #faf5e8 0%, var(--x) 100%)" gives both colours in it. "none" gives [].
function coloursIn(value: string, theme: Colours): string[] {
	const plain = value.replace(/var\(--([\w-]+)\)/g, (_, name: string) => theme[name]);

	return plain.match(/#[0-9a-f]{6}\b/gi) ?? [];
}

// "rgb(0 0 0 / .5)" over "#ffffff" gives "#808080". Both glass layers use this notation.
function over(glass: string, background: string): string {
	const [red, green, blue, alpha] = glass.match(/[\d.]+/g)!.map(Number);
	const channels = [red, green, blue].map((channel, i) => {
		const start = 1 + i * 2;
		const base = parseInt(background.slice(start, start + 2), 16);

		return Math.round(channel * alpha + base * (1 - alpha)).toString(16).padStart(2, '0');
	});

	return '#' + channels.join('');
}

// The formula of the web accessibility rules (WCAG 2). Black on white gives 21, two equal colours give 1.
function contrast(a: string, b: string): number {
	const [light, dark] = [a, b]
		.map((colour) => {
			const [red, green, blue] = [1, 3, 5].map((start) => {
				const part = parseInt(colour.slice(start, start + 2), 16) / 255;

				return part <= 0.04045 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4;
			});

			return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
		})
		.sort((x, y) => y - x);

	return (light + 0.05) / (dark + 0.05);
}

const texts = ['text', 'text-muted', 'text-faint', 'accent', 'accent-strong', 'accent-soft', 'link', 'secondary', 'success', 'warning', 'danger'];
const controls = ['border-control', 'focus-ring'];

it('knows the formula', () => {
	expect(contrast('#000000', '#ffffff')).toBeCloseTo(21, 5);
	expect(contrast('#777777', '#ffffff')).toBeCloseTo(4.48, 2);
});

describe.each(['celestial', 'amoled', 'parchment'])('the theme %s', (name) => {
	// The browser does the same: a role that the theme does not set comes from :root.
	const theme = { ...valuesOf(':root'), ...valuesOf(`[data-theme='${name}']`) };
	const surfaces = ['bg', 'bg-gradient', 'surface', 'surface-raised'].flatMap((role) => coloursIn(theme[role], theme));

	it.each([...texts.map((role) => [role, 4.5] as const), ...controls.map((role) => [role, 3] as const)])('%s has a contrast of at least %d', (role, least) => {
		const [colour] = coloursIn(theme[role], theme);

		expect(surfaces.length).toBeGreaterThanOrEqual(3);

		for (const surface of surfaces) {
			expect(contrast(colour, surface), `--${role} ${colour} on ${surface}`).toBeGreaterThanOrEqual(least);
		}
	});

	it('has readable text and a visible inner line in the selected library view', () => {
		const [text] = coloursIn(theme['accent-strong'], theme);
		const [line] = coloursIn(theme.accent, theme);

		for (const surface of surfaces) {
			const control = over(theme['surface-glass'], surface);
			const selected = over(theme['selection-glass'], control);

			expect(contrast(text, selected), surface).toBeGreaterThanOrEqual(4.5);
			expect(contrast(line, selected), surface).toBeGreaterThanOrEqual(3);
		}
	});

	it('has readable text on the main button', () => {
		const [text] = coloursIn(theme['on-accent'], theme);

		for (const role of ['accent', 'accent-strong', 'primary-top', 'primary-bottom']) {
			expect(contrast(text, coloursIn(theme[role], theme)[0]), role).toBeGreaterThanOrEqual(4.5);
		}
	});

	it('keeps cover lettering readable across titles', () => {
		const [foot] = coloursIn(theme['cover-foot'], theme);
		const artworks = Array.from({ length: 360 }, (_, i) => drawn('West of the Tin Orchard ' + i));
		expect(new Set(artworks.map(({ top }) => top)).size).toBeGreaterThan(180);

		// The title and author sit on an opaque foot, so no part of the art changes their contrast.
		for (const role of ['cover-ink', 'cover-byline']) {
			expect(contrast(coloursIn(theme[role], theme)[0], foot)).toBeGreaterThanOrEqual(4.5);
		}
	});
});
