import { expect, it } from 'vitest';
import { drawn, seeded } from '../src/lib/books/drawn';

it('draws the same art for the same title and all four patterns across titles', () => {
	const images = Array.from({ length: 96 }, (_, i) => drawn('West of the Tin Orchard ' + i));
	expect(new Set(images.map(({ pattern }) => pattern))).toEqual(new Set([0, 1, 2, 3]));
	expect(new Set(images.map((art) => JSON.stringify(art))).size).toBe(images.length);
	expect(drawn('West of the Tin Orchard 13')).toEqual(images[13]);

	for (const art of images) {
		expect(art.stars).toHaveLength(14);
		expect(art.stars.every(({ x, y }) => x >= 0 && x < 120 && y >= 0 && y < 112)).toBe(true);
	}
});

it('seeds names with astral characters and handles empty and hostile titles', () => {
	expect(seeded('\u{1f319}')()).not.toBe(seeded('\u{1f31f}')());
	expect(drawn('')).toEqual(drawn(''));
	expect(JSON.stringify(drawn('<svg onload=alert(1)>'))).not.toContain('<svg');
});
