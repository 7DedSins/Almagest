import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
	plugins: [
		sveltekit({
			compilerOptions: {
				// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},

			// adapter-static writes the finished site to web/build.
			// 200.html uses root-relative asset paths so direct visits to nested routes can load the app.
			adapter: adapter({ fallback: '200.html' })
		})
	],
	server: {
		fs: {
			// web/ is the Vite project. ".." is the repo root, so contracts/tokens.css can be imported.
			allow: ['..']
		}
	},
	build: {
		// Writes the licences of all packages inside the page to web/build/licences/web.txt. Settings links to it.
		license: { fileName: 'licences/web.txt' }
	},
	// "npm test" runs tests/pages.test.ts and every other file in tests/ that ends in .test.ts.
	test: {
		include: ['tests/**/*.test.ts'],
		// Without it, vitest gives an empty text for every style sheet, and the contrast test would have no colours.
		css: true
	}
});
