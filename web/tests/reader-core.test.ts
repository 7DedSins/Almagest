import { expect, it } from 'vitest';
import { cleanCss } from '../src/lib/reader/css';
import { readingDefaults, readPreferences } from '../src/lib/reader/prefs.svelte';
import { sha1 } from '../src/lib/reader/sha1';
import { bookStyles } from '../src/lib/reader/styles';

it('removes remote CSS loads and turns fixed text sizes into relative sizes', () => {
	const input = '\\40 import "https://evil.example/sheet"; p { background: \\75rl(h\\74tps\\3a\\2f\\2f evil.example/image); behavior: url(bad.htc); }';
	expect(cleanCss(input)).not.toMatch(/evil|behavior|@import/i);
	expect(cleanCss('p { font-size: 12pt; line-height: 24px; position: fixed; }'))
		.toBe('p { font-size: 1rem; line-height: 1.5rem; position: absolute; }');
	expect(cleanCss('p { background: url(../ink.png); }')).toContain('url(../ink.png)');
	expect(cleanCss('p { background: url("https://evil.example/a" crossorigin(anonymous)); }')).not.toMatch(/url\(\s*["']?https/);
});

it('keeps the signs that books write as numbers', () => {
	const quotes = 'q::before { content: "\\201C"; } .n::after { content: "\\A "; } .\\31 23 { color: red; }';
	expect(cleanCss(quotes)).toBe(quotes);
});

it.each([
	['abc', 'a9993e364706816aba3e25717850c26c9cd0d89d'],
	['', 'da39a3ee5e6b4b0d3255bfef95601890afd80709'],
	['a'.repeat(1000), '291e9a6c66994949b57ba5e650361e98fc36b1ba']
])('computes the font digest of %j', async (value, expected) => {
	expect(Buffer.from(await sha1(value)).toString('hex')).toBe(expected);
});

it('keeps usable preferences independently', () => {
	expect(readPreferences({ paper: 'night', size: 160, lines: 1.9, margins: 1.5, flow: 'scroll', font: 'dyslexic' }, true))
		.toEqual({ paper: 'sepia', size: 160, lines: 1.9, margins: 2, flow: 'scroll', font: 'dyslexic' });
	expect(readPreferences({ size: 175, lines: 2.3 }, false)).toEqual(readingDefaults(false));
});

it('writes font faces, colours and wrapping to the frame styles', () => {
	const prefs = { ...readingDefaults(false), size: 200, lines: 1.5, font: 'literata' } as const;
	const colours = { bg: '#142337', text: '#d7e2f0', link: '#8fe7ff', select: '#fff' };
	const [before, after] = bookStyles(prefs, colours, [{ url: 'blob:font', style: 'italic', weight: '100 900', range: 'U+20-7E' }]);
	expect(before).toContain('blob:font');
	expect(after).toContain('font-size: 200%');
	expect(after).toContain('line-height: 1.5 !important');
	expect(after).toContain('white-space: pre-wrap');
	expect(after).toContain('color-scheme: dark');
	expect(after).toContain('color: #8fe7ff');
	expect(bookStyles(readingDefaults(true), colours, [])[1]).not.toContain('transparent !important');
});
