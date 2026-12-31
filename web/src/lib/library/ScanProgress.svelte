<script lang="ts">
	import { ask, Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import type { ActiveScan } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Notice from '#lib/ui/Notice.svelte';

	let { scan }: { scan: ActiveScan } = $props();

	const phaseId = $props.id();
	const phases: Record<ActiveScan['phase'], string> = {
		LISTING: 'Looking for books',
		COMPARING: 'Comparing new files',
		OPENING: 'Reading titles and covers'
	};
	const numbers = new Intl.NumberFormat('en');
	let busy = $state(false);
	let errorText = $state('');
	const stopping = $derived(scan.stopping || busy);

	async function stop() {
		if (!session.isOwner || stopping) {
			return;
		}

		busy = true;
		errorText = '';

		try {
			// busy stays true: the scan needs a moment to end, and then this whole part goes away.
			await ask('stopScan');
		} catch (error) {
			// A scan can finish while the owner is pressing Stop.
			if (!(error instanceof Problem) || error.kind !== 'scan-not-running') {
				errorText = explain(error);
				busy = false;
			}
		}
	}
</script>

<section aria-labelledby={phaseId}>
	<p id={phaseId}>{phases[scan.phase]}</p>
	{#if scan.total}
		<progress aria-labelledby={phaseId} max={scan.total} value={scan.done}></progress>
		<p>{numbers.format(scan.done)} of {numbers.format(scan.total)}</p>
	{:else}
		<!-- Without a value, the bar only says that something is going on. -->
		<progress aria-labelledby={phaseId} max="1"></progress>
	{/if}
	{#if errorText}
		<Notice kind="danger">{errorText}</Notice>
	{/if}
	{#if session.isOwner}
		<div><Button busy={stopping} onclick={stop}>{stopping ? 'Stopping' : 'Stop'}</Button></div>
	{/if}
</section>

<style>
	section {
		display: grid;
		gap: var(--space-2);
		min-width: 0;
	}

	p {
		margin: 0;
	}

	progress {
		appearance: none;
		width: 100%;
		min-width: 0;
		height: var(--space-3);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-pill);
		background: var(--surface-raised);
		accent-color: var(--accent);
		overflow: hidden;
	}

	progress::-webkit-progress-bar {
		background: var(--surface-raised);
	}

	progress::-webkit-progress-value {
		background: var(--accent);
	}

	progress::-moz-progress-bar {
		background: var(--accent);
	}
</style>
