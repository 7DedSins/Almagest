import type { Cover } from '#lib/api/types.js';

// The server has each cover in these three widths, in pixels.
const widths = [160, 320, 640];

// coverAddress gives "/api/v1/covers/abab.../320.jpg". A key is 32 small hex digits, and nothing else may get into the address.
export function coverAddress(key: string, width: number): string | undefined {
	return /^[0-9a-f]{32}$/.test(key) ? `/api/v1/covers/${key}/${width}.jpg` : undefined;
}

// coverSet names all three pictures with their widths. The browser takes the smallest one that is sharp enough.
export function coverSet(key: string): string | undefined {
	return coverAddress(key, 160) && widths.map((width) => `${coverAddress(key, width)} ${width}w`).join(', ');
}

// coverColour gives the quiet colour of a cover, for example "#445566". It is there before the picture and goes into a style, so only a real colour may pass.
export function coverColour(cover: Cover | null): string | undefined {
	const colour = cover?.colors[1] ?? '';

	return /^#[0-9a-f]{6}$/i.test(colour) ? colour : undefined;
}
