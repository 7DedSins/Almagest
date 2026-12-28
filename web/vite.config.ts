import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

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
	}
});
