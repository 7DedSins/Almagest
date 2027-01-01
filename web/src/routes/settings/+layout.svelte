<script lang="ts">
	import { page } from '$app/state';
	import type { Snippet } from 'svelte';
	import { resolve } from '$app/paths';
	import { ask } from '#lib/api/client.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import Icon from '#lib/ui/Icon.svelte';
	import Tag from '#lib/ui/Tag.svelte';
	import { count } from '#lib/ui/words.js';

	let { children }: { children: Snippet } = $props();

	const you = [
		['/settings/account', 'Account', 'user'],
		['/settings/appearance', 'Appearance', 'moon'],
		['/settings/reading', 'Reading', 'book-open'],
		['/settings/devices', 'Devices', 'monitor']
	] as const;
	const access = [
		['/settings/keys', 'API keys', 'key'],
		['/settings/apps', 'E-reader apps', 'tablet'],
		['/settings/api', 'What the API can do', 'code']
	] as const;
	const library = [
		['/settings/libraries', 'Libraries and folders', 'folder'],
		['/settings/scans', 'Scans', 'refresh-cw'],
		['/settings/problems', 'Problems', 'triangle-alert']
	] as const;
	const server = [
		['/settings/people', 'People', 'users'],
		['/settings/security', 'Security', 'shield'],
		['/settings/storage', 'Storage and copies', 'hard-drive'],
		['/settings/backups', 'Backups', 'archive']
	] as const;
	const about = ['/settings/about', 'About', 'info'] as const;
	const groups = $derived(session.isOwner
		? [['You', you], ['Access', access], ['Library', library], ['Server', [...server, about]]] as const
		: [['You', [...you, about]], ['Access', access]] as const);

	const list = $derived(page.route.id === '/settings');
	const current = $derived(list ? '/settings/account' : page.route.id);
	const problems = load((signal) => session.isOwner
		? ask('listProblems', { query: { limit: 1 } }, signal)
		: Promise.resolve(undefined));
	const total = $derived(Object.values(problems.data?.counts ?? {}).reduce((sum, value) => sum + value, 0));
</script>

<div class={['settings', list && 'index']}>
	<div class="menu">
		{#if list}<h1>Settings</h1>{/if}
		<nav aria-label="Settings">
			{#each groups as [heading, links] (heading)}
				<h2>{heading}</h2>
				<ul role="list">
					{#each links as [path, label, icon] (path)}
						<li>
							{#if list && path === current}
								<a class="phone-account" href={resolve(path)}><Icon name={icon} /> <span class="label">{label}</span></a>
							{/if}
							<a class={list && path === current ? 'wide-account' : undefined} href={resolve(path)} aria-current={path === current ? 'page' : undefined}>
								<Icon name={icon} />
								<span class="label">{label}</span>
								{#if path === '/settings/problems' && total}
									<Tag tone="warning">{count(total)}<span class="only-heard"> problems</span></Tag>
								{/if}
							</a>
						</li>
					{/each}
				</ul>
			{/each}
		</nav>
	</div>
	<div class="content">
		{#if !list}
			<a class="back" href={resolve('/settings')}><Icon name="arrow-left" /> Settings</a>
		{/if}
		{@render children()}
	</div>
</div>

<style>
	.settings {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-5);
		overflow-wrap: anywhere;
	}
	.settings > * { min-width: 0; }

	/* The same room between all cards and notices of a page. Page gives its heading a margin of its own.
	   Columns here and in the cards are flex and not grid: Safari needed 1.5 seconds to lay out five grids inside each other. */
	.content { display: flex; flex-direction: column; gap: var(--space-4); max-width: 56rem; }
	.content :global(> header) { margin-bottom: 0; }

	h1 { margin: 0; color: var(--accent-soft); }
	h2 {
		margin: var(--space-4) var(--space-3) var(--space-1);
		font-family: var(--font-ui);
		font-size: var(--text-overline);
		font-weight: 700;
		letter-spacing: var(--tracking-overline);
		text-transform: uppercase;
		color: var(--text-muted);
	}
	ul { list-style: none; padding: 0; margin: 0; }
	nav a {
		display: flex;
		align-items: center;
		gap: var(--space-3);
		min-height: var(--tap-min);
		padding: var(--space-1) var(--space-3);
		border-radius: var(--radius-md);
		color: var(--text);
		text-decoration: none;
	}
	nav a:hover { background: var(--surface-glass); }
	nav a[aria-current] { background: var(--selection-glass); color: var(--accent-strong); }
	.label { flex: 1 1 auto; min-width: 0; }
	.back {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
		width: fit-content;
		min-height: var(--tap-min);
		color: var(--text-muted);
		text-decoration: none;
	}

	@media (width < 62.5em) {
		.index .content, .settings:not(.index) .menu, .settings .wide-account { display: none; }
	}

	@media (width >= 62.5em) {
		.settings { grid-template-columns: minmax(0, 14.5rem) minmax(0, 1fr); gap: 2.5rem; }
		h1, .back, .settings .phone-account { display: none; }
		nav h2:first-child { margin-top: 0; }
	}
</style>
