import { expect, it } from 'vitest';
import { icons } from '../src/lib/ui/icons';

// Every file of the app as text. The key is its path, for example "../src/routes/+page.svelte".
const files: Record<string, string> = import.meta.glob('../src/**/*.{ts,svelte,html,css}', { query: '?raw', import: 'default', eager: true });
const all = Object.entries(files);

// "+page.svelte:12" for each line that has the pattern.
function linesWith(pattern: RegExp): string[] {
	return all.flatMap(([path, text]) => text.split('\n').flatMap((line, i) => (pattern.test(line) ? [`${path}:${i + 1}`] : [])));
}

it('looks at real files', () => {
	expect(all.length).toBeGreaterThan(10);
	expect(files['../src/app.html']).toContain('<!doctype html>');
	expect(files['../src/lib/fonts.css']).toContain('@font-face');
});

// Titles and descriptions come from strangers. Svelte shows {title} as text, and only these ways would run it as HTML.
it('never shows text as HTML', () => {
	expect(linesWith(/\{@html|innerHTML|outerHTML|insertAdjacentHTML|srcdoc|document\.write|DOMParser|createContextualFragment/)).toEqual([]);
});

// The page must work without the internet and tell nobody that it is used.
it('names no other website', () => {
	expect(linesWith(/https?:\/\/(?!svelte\.dev\/docs)|["'(]\/\/[a-z]/i)).toEqual([]);
});

// Components use the roles, so that every theme fits. Colours of covers come from the server and are checked where they are used.
it('uses the colours of the theme only', () => {
	const styles = all.filter(([path]) => path.endsWith('.svelte')).map(([path, text]) => [path, text.slice(text.indexOf('<style>'))] as const);

	for (const [path, style] of styles) {
		expect(style.match(/#[0-9a-f]{3,8}\b|\brgba?\(|\bhsla?\(|var\(--(sky|dusk|mist|gold|cream|aqua|violet|rose|leaf)-/gi), path).toBeNull();
	}
});

it('uses every icon that it has', () => {
	const text = all.filter(([path]) => !path.endsWith('/icons.ts')).map(([, content]) => content).join('\n');

	for (const name of Object.keys(icons)) {
		expect(text.includes(`"${name}"`) || text.includes(`'${name}'`), name).toBe(true);
	}
});
