<script lang="ts">
	import { onMount, setContext, untrack, type Snippet } from 'svelte';
	import { beforeNavigate } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { ask } from '#lib/api/client.js';
	import { load } from '#lib/api/loader.svelte.js';
	import Sky from '#lib/ui/Sky.svelte';
	import favicon from '#lib/assets/favicon.svg';
	import { live } from '#lib/api/live.svelte.js';
	import { forgetPages } from '#lib/api/pages.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import { search } from '#lib/books/search.svelte.js';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Menu from '#lib/ui/Menu.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import { theme } from '#lib/ui/theme.svelte.js';
	import SetUp from '#lib/welcome/SetUp.svelte';
	import SignIn from '#lib/welcome/SignIn.svelte';
	// From src/routes, three levels up is the repo root. This file defines --bg, --accent, and the fonts.
	import '../../../contracts/tokens.css';
	import '#lib/fonts.css';

	// children is the page drawn inside this shell. For "/" that page is +page.svelte.
	let { children }: { children: Snippet } = $props();
	// True while "Try again" waits for the server.
	let retrying = $state(false);
	let menuHeight = $state(0);
	const atHome = $derived(page.url.pathname === resolve('/'));
	const isReader = (id: string | null | undefined) => id === '/read' || !!id?.startsWith('/read/');
	const reading = $derived(isReader(page.route.id ?? page.url.pathname));

	beforeNavigate(({ from, to, willUnload, cancel }) => {
		if (!willUnload && to && isReader(from?.route.id ?? from?.url.pathname) !== isReader(to.route.id ?? to.url.pathname)) {
			cancel();
			// For popstate the address may already be the destination.
			if (location.href === to.url.href) location.reload();
			else location.href = to.url.href;
		}
	});

	$effect(() => {
		if (reading && session.state === 'setup') location.replace(resolve('/'));
	});

	const roots = load(async (signal) => {
		if (!reading && session.state === 'signed-in') {
			return ask('listShelf', { query: { view: 'folders', limit: 60 } }, signal);
		}
	});
	const shelves = $derived(roots.data?.items.filter((card) => card.folder && card.folder.folders > 0) ?? []);

	setContext('top shelves', () => shelves);

	$effect(() => {
		document.documentElement.style.setProperty('--menu-height', menuHeight + 'px');
		return () => document.documentElement.style.removeProperty('--menu-height');
	});

	onMount(() => {
		theme.start();
		void session.start();

		return () => live.stop();
	});

	$effect(() => {
		const signedIn = !reading && session.state === 'signed-in';

		// start and stop read things of their own. Without untrack, this would run again whenever one of them changes.
		untrack(() => {
			if (signedIn) {
				live.start();
			} else {
				live.stop();
				// Nothing of this person may be left for the next one at this computer.
				libraries.forget();
				forgetPages();
				search.forget();
			}
		});
	});

	$effect(() => {
		// Runs after a sign-in, and again whenever the server says that something changed.
		void live.version;

		if (!reading && session.state === 'signed-in') {
			const home = atHome;
			untrack(() => void libraries.refresh(home));
		}
	});

	async function retry() {
		retrying = true;

		try {
			await session.start();
		} finally {
			retrying = false;
		}
	}
</script>

<svelte:window onpageshow={(event) => {
	if (event.persisted && !reading && session.state === 'signed-in') live.version++;
}} />

<svelte:head>
	<link rel="icon" href={favicon} />
	{#if session.state !== 'signed-in' && session.state !== 'setup'}
		<title>Almagest</title>
	{/if}
</svelte:head>

{#if !reading}<Sky />{/if}

{#if session.state === 'signed-in' && reading}
	{@render children()}
{:else if session.state === 'signed-in'}
	<a class="skip" href="#content">Skip to the content</a>
	<div class="frame">
		<div class="menu" bind:offsetHeight={menuHeight}><Menu {shelves} /></div>
		<main class="content" id="content" tabindex="-1">
			{#if session.passwordIsMade}
				<div class="password-notice">
					<Notice kind="info">
						Almagest made your password. Choose one of your own, so that only you know it.
						{#snippet action()}
							<Button href={resolve('/settings/account') + '#password'}>Choose a password</Button>
						{/snippet}
					</Notice>
				</div>
			{/if}
			{@render children()}
		</main>
	</div>
{:else}
	<div class="welcome">
		<main id="content">
			{#if session.state === 'setup' && !reading}
				<SetUp />
			{:else}
				<h1>Almagest</h1>
			{/if}
			{#if session.state === 'starting'}
				<Loading />
			{:else if session.state === 'unreachable' || session.state === 'proxy'}
				<Notice kind="danger">
					{#if session.state === 'unreachable'}
						Almagest does not answer. Perhaps it is starting, or your network is off.
					{:else}
						This page came through a reverse proxy that Almagest does not know.
						The owner must add its address to <code>server.trusted_proxies</code>.
						The server log shows the address.
					{/if}
				</Notice>
				<Button busy={retrying} onclick={retry}><Icon name="refresh-cw" /> Try again</Button>
			{:else if session.state === 'signed-out'}
				<SignIn />
			{/if}
		</main>
	</div>
{/if}

<style>
	:global(*), :global(*::before), :global(*::after) {
		box-sizing: border-box;
	}

	:global(html) {
		background: var(--bg);
		-webkit-text-size-adjust: 100%;
	}

	:global(body) {
		margin: 0;
		min-height: 100dvh;
		background: var(--bg-gradient) fixed;
		background-color: var(--bg);
		color: var(--text);
		font-family: var(--font-ui);
		font-size: var(--text-body);
		line-height: var(--leading-normal);
	}

	:global(h1), :global(h2), :global(h3), :global(h4), :global(h5), :global(h6) {
		font-family: var(--font-display);
		font-weight: 500;
		line-height: var(--leading-tight);
		text-wrap: balance;
	}

	/* Smaller on a phone, so that a long word such as "Settings" or "Appearance" fits at twice the text size too. */
	:global(h1) {
		font-size: clamp(1.75rem, 8vw, var(--text-display));
	}

	:global(h2) {
		font-size: clamp(1.25rem, 6.5vw, var(--text-title));
	}

	:global(button), :global(input), :global(select), :global(textarea) {
		font: inherit;
	}

	/* One rule for the whole page, so nothing can be without a visible focus. */
	:global(:focus-visible) {
		outline: 2px solid var(--focus-ring);
		outline-offset: 2px;
	}

	/* Words for screen readers only, for example the name of the device behind the button "End". */
	:global(.only-heard) {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
	}

	:global(code) {
		font-family: var(--font-mono);
	}

	.skip {
		position: fixed;
		z-index: 6;
		top: max(var(--space-2), env(safe-area-inset-top));
		left: max(var(--space-2), env(safe-area-inset-left));
		display: flex;
		align-items: center;
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		max-width: calc(100% - var(--space-5));
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		background: var(--surface);
		color: var(--link);
		overflow-wrap: anywhere;
	}

	.skip:not(:focus) {
		clip-path: inset(50%);
	}

	/* The page itself has the focus after "Skip to the content". Its line must stay inside the window. */
	.content:focus-visible {
		outline-offset: calc(-1 * var(--space-1));
	}

	.frame, .welcome {
		position: relative;
	}

	.frame {
		display: grid;
		/* The menu comes first in the HTML, so the keyboard meets it first. On a phone it is drawn below. */
		grid-template-areas: 'content' 'menu';
		grid-template-columns: minmax(0, 1fr);
		grid-template-rows: 1fr auto;
		min-height: 100dvh;
	}

	.menu {
		grid-area: menu;
		min-width: 0;
	}

	.content {
		grid-area: content;
		width: 100%;
		max-width: var(--content-max);
		min-width: 0;
		margin-inline: auto;
		padding: var(--gutter);
		padding-top: max(var(--gutter), env(safe-area-inset-top));
		padding-left: max(var(--gutter), env(safe-area-inset-left));
		padding-right: max(var(--gutter), env(safe-area-inset-right));
		overflow-wrap: anywhere;
	}

	.password-notice {
		margin-bottom: var(--space-5);
	}

	.welcome {
		display: grid;
		place-items: center;
		min-height: 100dvh;
		padding: var(--gutter);
		padding-top: max(var(--gutter), env(safe-area-inset-top));
		padding-bottom: max(var(--gutter), env(safe-area-inset-bottom));
		padding-left: max(var(--gutter), env(safe-area-inset-left));
		padding-right: max(var(--gutter), env(safe-area-inset-right));
	}

	.welcome main {
		display: grid;
		justify-items: start;
		gap: var(--space-4);
		width: 100%;
		max-width: 28rem;
		min-width: 0;
		overflow-wrap: anywhere;
	}

	.welcome h1 {
		justify-self: center;
		margin: 0;
		color: var(--accent-soft);
		font-size: clamp(2rem, 12vw, 3.2rem);
	}

	@media (width < 37.5em) and (height >= 30em) {
		.menu {
			position: fixed;
			inset-inline: max(.75rem, env(safe-area-inset-left)) max(.75rem, env(safe-area-inset-right));
			bottom: max(.75rem, env(safe-area-inset-bottom));
			z-index: 5;
		}

		.content {
			padding-bottom: calc(var(--menu-height, 0px) + 1.5rem + env(safe-area-inset-bottom));
		}

		:global(html) {
			scroll-padding-bottom: calc(var(--menu-height, 0px) + 1.5rem + env(safe-area-inset-bottom));
		}
	}

	@media (width >= 37.5em) {
		.frame {
			grid-template-areas: 'menu content';
			grid-template-columns: 5.5rem minmax(0, 1fr);
			grid-template-rows: 1fr;
		}
	}

	@media (width >= 68.75em) {
		.frame {
			grid-template-columns: 14.75rem minmax(0, 1fr);
		}
	}
</style>
