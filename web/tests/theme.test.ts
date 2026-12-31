import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import script from '../static/theme.js?raw';
import shell from '../src/app.html?raw';

const names = ['system', 'celestial', 'amoled', 'parchment'] as const;
let saved: Record<string, string>;
let root: { dataset: Record<string, string> };
let light: { matches: boolean; listeners: Array<() => void> };

beforeEach(() => {
	saved = {};
	root = { dataset: {} };
	light = { matches: false, listeners: [] };
	vi.stubGlobal('localStorage', {
		getItem: (key: string) => saved[key] ?? null,
		setItem: (key: string, value: string) => (saved[key] = value)
	});
	vi.stubGlobal('document', { documentElement: root });
	vi.stubGlobal('matchMedia', (question: string) => ({
		media: question,
		get matches() {
			return question === '(prefers-color-scheme: light)' && light.matches;
		},
		addEventListener: (_: string, listener: () => void) => light.listeners.push(listener)
	}));
	vi.resetModules();
});

afterEach(() => vi.unstubAllGlobals());

const load = async () => (await import('../src/lib/ui/theme.svelte')).theme;
// The script before the first paint, exactly as the browser runs it.
const runScript = () => new Function(script)();

describe('the script before the first paint', () => {
	it('is asked for in the head, before anything else can paint', () => {
		const head = shell.slice(0, shell.indexOf('</head>'));

		expect(head).toContain('<script src="%sveltekit.assets%/theme.js"></script>');
	});

	// Two places decide about the theme, so they are compared in every case.
	it.each([...names, 'something old', undefined].flatMap((name) => [true, false].map((isLight) => [name, isLight] as const)))(
		'agrees with the page for %s, light system: %s',
		async (name, isLight) => {
			light.matches = isLight;

			if (name) {
				saved['almagest-theme'] = name;
			}

			runScript();
			const early = root.dataset.theme;
			root.dataset = {};
			(await load()).start();

			expect(root.dataset.theme).toBe(early);
			expect(['celestial', 'amoled', 'parchment']).toContain(early);
		}
	);

	it('works when the browser allows no saved data', () => {
		vi.stubGlobal('localStorage', {
			getItem: () => {
				throw new Error('not allowed');
			}
		});
		runScript();

		expect(root.dataset.theme).toBe('celestial');
	});
});

describe('choosing a theme', () => {
	it('begins with the dark one', async () => {
		const theme = await load();
		theme.start();

		expect(theme.name).toBe('celestial');
		expect(root.dataset.theme).toBe('celestial');
	});

	it('shows and remembers the choice', async () => {
		const theme = await load();
		theme.start();
		theme.choose('parchment');

		expect(theme.name).toBe('parchment');
		expect(root.dataset.theme).toBe('parchment');
		expect(saved['almagest-theme']).toBe('parchment');
	});

	it('follows the system only when it is told to', async () => {
		const theme = await load();
		theme.start();
		theme.choose('system');
		expect(root.dataset.theme).toBe('celestial');
		light.matches = true;
		light.listeners.forEach((listener) => listener());
		expect(root.dataset.theme).toBe('parchment');
		theme.choose('amoled');
		light.listeners.forEach((listener) => listener());
		expect(root.dataset.theme).toBe('amoled');
	});

	it('changes the page also when it cannot be saved', async () => {
		const theme = await load();
		theme.start();
		vi.stubGlobal('localStorage', {
			setItem: () => {
				throw new Error('full');
			}
		});
		theme.choose('amoled');

		expect(root.dataset.theme).toBe('amoled');
	});
});
