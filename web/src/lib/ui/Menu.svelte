<script lang="ts">
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import { count } from '#lib/ui/words.js';
	import Icon from './Icon.svelte';

	const links = [
		{ path: '/', label: 'Home', icon: 'house' },
		{ path: '/books', label: 'Library', icon: 'library' },
		{ path: '/search', label: 'Search', icon: 'search' },
		{ path: '/settings', label: 'Settings', icon: 'settings' }
	] as const;

	// Pages about books belong to the entry Library.
	const libraryParts = ['book', 'books', 'library', 'author', 'authors', 'series'];

	// place('/series/abc') gives '/books', the entry that is marked then.
	function place(path: string) {
		// '/settings/readers' gives 'settings'. A whole part is compared, so '/bookshelf' is not '/book'.
		const [, first] = path.split('/');

		return libraryParts.includes(first) ? '/books' : '/' + first;
	}

	const entries = $derived(libraries.list?.map((library) => ({
		...library,
		href: resolve('/library/[id]', { id: library.id })
	})) ?? []);
	// On desktop the open library itself is marked in the list below. Then the entry Library only says "somewhere in here", which is aria-current="true".
	const activeLibrary = $derived(entries.find(({ href }) => href === page.url.pathname));
	const current = $derived(place(page.url.pathname));
</script>

<nav aria-label="Main">
	<p class="wordmark">Almagest</p>
	<ul role="list">
		{#each links as { path, label, icon } (path)}
			<li>
				<a href={resolve(path)} aria-current={current !== path ? undefined : activeLibrary ? 'true' : 'page'}>
					<Icon name={icon} />
					{label}
				</a>
			</li>
		{/each}
	</ul>
	{#if entries.length}
		<div class="libraries">
			<p id="menu-libraries">Libraries</p>
			<ul role="list" aria-labelledby="menu-libraries">
				{#each entries as library (library.id)}
					<li>
						<a href={library.href} aria-current={activeLibrary?.id === library.id ? 'page' : undefined}>
							<span>{library.name}</span>
							<span class="count">{count(library.books)}</span>
						</a>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
</nav>

<style>
	nav {
		min-width: 0;
		padding: var(--space-2);
		padding-left: max(var(--space-2), env(safe-area-inset-left));
		padding-right: max(var(--space-2), env(safe-area-inset-right));
		padding-bottom: calc(var(--space-2) + env(safe-area-inset-bottom));
		border-top: 1px solid var(--border);
		background: var(--bg);
	}

	.libraries, .wordmark {
		display: none;
	}

	ul {
		display: grid;
		/* With twice the text size on a small phone, the four entries become two rows of two. */
		grid-template-columns: repeat(auto-fit, minmax(4rem, 1fr));
		gap: var(--space-1);
		margin: 0;
		padding: 0;
		list-style: none;
	}

	li {
		min-width: 0;
	}

	a {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: var(--space-1);
		min-height: var(--tap-min);
		min-width: var(--tap-min);
		height: 100%;
		padding: var(--space-2) var(--space-1);
		border-radius: var(--radius-md);
		color: var(--text-muted);
		font-size: var(--text-label);
		text-align: center;
		text-decoration: none;
		overflow-wrap: anywhere;
		position: relative;
	}

	a:hover {
		color: var(--text);
	}

	a[aria-current] {
		background: var(--surface);
		color: var(--accent);
	}

	a[aria-current]::after {
		content: '';
		position: absolute;
		inset-block-end: 0;
		width: var(--space-5);
		height: var(--space-1);
		border-radius: var(--radius-pill);
		background: currentColor;
	}

	@media (width >= 37.5em) {
		nav {
			position: sticky;
			top: 0;
			height: 100dvh;
			padding-top: max(var(--space-2), env(safe-area-inset-top));
			overflow: auto;
			border-top: 0;
			background: none;
			border-right: 1px solid var(--border);
		}

		ul {
			grid-template-columns: minmax(0, 1fr);
		}

		a[aria-current]::after {
			inset-block-end: auto;
			inset-inline-start: 0;
			width: var(--space-1);
			height: var(--space-5);
		}
	}

	@media (width >= 68.75em) {
		/* The library below is marked, so this one is not. */
		a[aria-current='true'] {
			background: none;
			color: var(--text-muted);
		}

		a[aria-current='true']::after {
			display: none;
		}

		.libraries {
			display: block;
			margin-top: var(--space-5);
		}

		.libraries p {
			margin: 0 var(--space-3) var(--space-2);
			color: var(--text-muted);
			font-size: var(--text-label);
		}

		.libraries a {
			justify-content: space-between;
		}

		.count {
			flex: none;
			font-size: var(--text-label);
		}

		.wordmark {
			display: block;
			margin: var(--space-3) var(--space-2) var(--space-5);
			color: var(--accent-soft);
			font-family: var(--font-display);
			font-size: var(--text-title);
			font-weight: 500;
			overflow-wrap: anywhere;
		}

		a {
			flex-direction: row;
			justify-content: flex-start;
			gap: var(--space-2);
			padding-inline: var(--space-3);
			font-size: var(--text-body);
			text-align: start;
		}
	}
</style>
