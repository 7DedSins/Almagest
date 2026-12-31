import { describe, expect, it } from 'vitest';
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

	it('has readable text on the main button', () => {
		const [text] = coloursIn(theme['on-accent'], theme);

		for (const role of ['accent', 'accent-strong']) {
			expect(contrast(text, coloursIn(theme[role], theme)[0]), role).toBeGreaterThanOrEqual(4.5);
		}
	});
});
