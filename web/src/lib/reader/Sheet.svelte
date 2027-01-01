<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import Icon from '#lib/ui/Icon.svelte';

	let { title, side = false, close, children }: { title: string; side?: boolean; close?: () => void; children: Snippet } = $props();
	let dialog: HTMLDialogElement;
	const heading = $props.id();

	onMount(() => {
		const previous = document.activeElement;
		dialog.showModal();

		return () => {
			dialog.close();
			if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
		};
	});
</script>

<dialog bind:this={dialog} class={[side && 'side']} aria-labelledby={heading} onclose={close} oncancel={(event) => { if (!close) event.preventDefault(); }}>
	<header>
		<h2 id={heading}>{title}</h2>
		{#if close}<button type="button" aria-label="Close" onclick={() => dialog.close()}><Icon name="x" /></button>{/if}
	</header>
	{@render children()}
</dialog>

<style>
	dialog { position: fixed; inset: auto 0 max(.75rem, env(safe-area-inset-bottom)); max-inline-size: min(26rem, calc(100% - 1.5rem)); margin-inline: auto .75rem; inline-size: 100%; max-block-size: calc(100dvh - 1.5rem); padding: 1rem; overflow: auto; overflow-wrap: anywhere; background: var(--surface); color: var(--text); border: 1px solid var(--border-control); border-radius: var(--radius-lg); }
	dialog::backdrop { background: var(--scrim); }
	.side { inset: 0 auto 0 0; margin: 0; max-block-size: 100%; block-size: 100%; max-inline-size: min(26rem, 100%); border-radius: 0; }
	@media (width < 37.5em) { .side { max-inline-size: 100%; } }
	header { display: flex; align-items: center; justify-content: space-between; gap: .5rem; margin-bottom: .5rem; }
	h2 { margin: 0; font-size: var(--text-title); }
	button { flex: none; min-inline-size: 44px; min-block-size: 44px; border: 0; border-radius: var(--radius-md); color: inherit; background: transparent; cursor: pointer; }
</style>
