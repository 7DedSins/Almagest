// Runs before the first paint, so a light page never flashes dark. The choice is made in src/lib/ui/theme.svelte.ts, and a test compares both.
(() => {
	let name = 'celestial';

	try {
		const saved = localStorage.getItem('almagest-theme');

		if (saved === 'amoled' || saved === 'parchment') {
			name = saved;
		} else if (saved === 'system' && matchMedia('(prefers-color-scheme: light)').matches) {
			name = 'parchment';
		}
	} catch {
		// Some browsers allow no saved data. Then the normal theme stays.
	}

	document.documentElement.dataset.theme = name;
})();
