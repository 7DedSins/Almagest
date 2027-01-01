import type { Preferences } from './prefs.svelte.js';

export type Colours = { bg: string; text: string; link: string; select: string };
export type FontAddress = { url: string; weight: string; style: string; range: string };

export function pageColours(element: HTMLElement): Colours {
	const style = getComputedStyle(element);
	return {
		bg: style.getPropertyValue('--page-bg').trim(),
		text: style.getPropertyValue('--page-text').trim(),
		link: style.getPropertyValue('--page-link').trim(),
		select: style.getPropertyValue('--page-select').trim()
	};
}

export function bookStyles(prefs: Preferences, colours: Colours, fontAddresses: FontAddress[]): [string, string] {
	const dark = prefs.paper === 'dusk' || prefs.paper === 'black';
	const faces = fontAddresses.map(({ url, weight, style, range }) =>
		'@font-face { font-family: ReaderFont; src: url("' + url + '") format("woff2"); font-weight: ' + weight +
		'; font-style: ' + style + '; font-display: swap; unicode-range: ' + range + '; }').join('\n');

	return [
		// This stands before the styles of the book, so it only counts where the book says nothing.
		faces + '\nhtml { color: ' + colours.text + '; font-family: Georgia, "Noto Serif", serif; line-height: 1.5; }',
		[
			'html { font-size: ' + prefs.size + '% !important; background-color: ' + colours.bg + ' !important; color-scheme: ' + (dark ? 'dark' : 'light') + '; }',
			'body { overflow-wrap: anywhere; hyphens: auto; widows: 2; orphans: 2; }',
			dark ? '*:not(img, picture, svg, svg *) { color: ' + colours.text + ' !important; background: transparent !important; } html { background-color: ' + colours.bg + ' !important; }' : '',
			'a[href], [data-outside] { color: ' + colours.link + ' !important; text-decoration: underline; cursor: pointer; }',
			'::selection { background-color: ' + colours.select + '; }',
			fontAddresses.length ? '*:not(code, pre, kbd, samp, tt, math, :is(code, pre, kbd, samp, tt, math) *) { font-family: ReaderFont, serif !important; }' : '',
			prefs.lines ? 'p, li, blockquote, dd, div { line-height: ' + prefs.lines + ' !important; }' : '',
			'p, li, dd, blockquote, div, td, th { overflow-wrap: anywhere !important; } img, svg { max-inline-size: 100% !important; } pre { white-space: pre-wrap !important; overflow-wrap: anywhere; }',
			'table { max-inline-size: 100% !important; table-layout: fixed; overflow-wrap: anywhere; } td, th { min-inline-size: 0 !important; }'
		].join('\n')
	];
}
