<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import { explain } from '#lib/api/explain.js';
	import Button from './Button.svelte';
	import Notice from './Notice.svelte';

	// A question before something that cannot be undone, or that somebody may press by accident. Put it on the page with {#if}: it opens
	// at once, and onclose is the moment to take it away again.
	let { title, action, danger = false, children, onconfirm, onclose }: {
		title: string;
		// The words on the button, for example "Delete for ever". They say what happens, so nobody has to think about "OK".
		action: string;
		danger?: boolean;
		children: Snippet;
		// It may throw a Problem. Then the window stays open and says why.
		onconfirm: () => Promise<void>;
		onclose: () => void;
	} = $props();

	const id = $props.id();
	let dialog: HTMLDialogElement | undefined = $state();
	let busy = $state(false);
	let problem = $state.raw<unknown>();

	// showModal keeps the keyboard inside the window, closes it with Escape, and gives the focus back to the button that opened it.
	onMount(() => dialog?.showModal());

	async function confirm() {
		busy = true;
		problem = undefined;

		try {
			await onconfirm();
			dialog?.close();
		} catch (error) {
			problem = error;
		} finally {
			busy = false;
		}
	}
</script>

<dialog bind:this={dialog} aria-labelledby={id} {onclose}>
	<h2 {id}>{title}</h2>
	<div class="text">{@render children()}</div>
	{#if problem}
		<Notice kind="danger">{explain(problem)}</Notice>
	{/if}
	<div class="actions">
		<!-- The harmless button comes first, so it has the focus when the window opens. -->
		<Button onclick={() => dialog?.close()}>Cancel</Button>
		<Button kind={danger ? 'danger' : 'primary'} {busy} onclick={confirm}>{action}</Button>
	</div>
</dialog>

<style>
	dialog {
		width: min(28rem, 100vw - 2 * var(--space-4));
		max-height: calc(100dvh - 2 * var(--space-4));
		overflow: auto;
		padding: var(--space-5);
		border: 1px solid var(--border);
		border-radius: var(--radius-lg);
		background: var(--surface);
		color: var(--text);
		box-shadow: var(--shadow-raised);
		overflow-wrap: anywhere;
	}

	dialog::backdrop {
		background: var(--scrim);
	}

	h2 {
		margin: 0 0 var(--space-3);
	}

	.text {
		display: grid;
		gap: var(--space-2);
		margin-bottom: var(--space-4);
	}

	.text :global(p) {
		margin: 0;
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		justify-content: flex-end;
		gap: var(--space-2);
		margin-top: var(--space-4);
	}
</style>
