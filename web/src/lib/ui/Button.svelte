<script lang="ts">
	import type { Snippet } from 'svelte';

	// With href it is a link that looks like a button. busy is for the time until the server has answered.
	let {
		kind = 'quiet',
		type = 'button',
		busy = false,
		expanded,
		href,
		download,
		onclick,
		children
	}: {
		kind?: 'primary' | 'quiet' | 'danger';
		type?: 'button' | 'submit';
		busy?: boolean;
		expanded?: boolean;
		href?: string;
		download?: boolean;
		onclick?: (event: MouseEvent) => void;
		children: Snippet;
	} = $props();

	let element: HTMLElement | undefined = $state();

	// A form that closes gives the focus back to the button that opened it.
	export function focus() {
		element?.focus();
	}

	function press(event: MouseEvent) {
		if (busy) {
			// A button with "disabled" would lose the focus of the keyboard. This one keeps it, so the press is stopped here. Otherwise it would send its form.
			event.preventDefault();
			return;
		}

		onclick?.(event);
	}
</script>

{#if href !== undefined}
	<a class={kind} {href} download={download ? '' : undefined} {onclick} bind:this={element}>
		{@render children()}
	</a>
{:else}
	<button class={kind} {type} aria-disabled={busy || undefined} aria-expanded={expanded} onclick={press} bind:this={element}>
		{@render children()}
	</button>
{/if}

<style>
	a, button {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: var(--space-2);
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		max-width: 100%;
		padding: var(--space-2) var(--space-4);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-pill);
		background: transparent;
		color: var(--text);
		font: inherit;
		font-weight: 600;
		text-align: center;
		text-decoration: none;
		overflow-wrap: anywhere;
		cursor: pointer;
	}

	.primary {
		border-color: var(--accent);
		background: var(--button-primary-fill, var(--accent));
		box-shadow: var(--button-primary-shadow, none);
		color: var(--on-accent);
	}

	.danger {
		border-color: var(--danger);
		color: var(--danger);
	}

	[aria-disabled='true'] {
		background: var(--surface-raised);
		cursor: wait;
	}

	.primary[aria-disabled='true'], .quiet[aria-disabled='true'] {
		color: var(--text-muted);
	}
</style>
