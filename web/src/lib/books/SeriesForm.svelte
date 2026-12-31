<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import { ask, Problem } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import type { Book, Operations } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Notice from '#lib/ui/Notice.svelte';

	// ondone gets the changed book, or nothing after "Cancel".
	let { book, ondone }: { book: Book; ondone: (book?: Book) => void } = $props();

	// Only the beginning counts. A scan in the background must not change what somebody types.
	const first = untrack(() => book.series[0]);
	let name = $state(first?.name ?? '');
	let number = $state(first?.number ?? '');
	let nameField: ReturnType<typeof Field> | undefined = $state();
	let problem = $state.raw<unknown>();
	let busy = $state(false);
	const known = load((signal) => ask('listSeries', { query: { limit: 100 } }, signal));
	const atName = $derived(problem instanceof Problem && problem.kind === 'bad-series');

	onMount(() => nameField?.focus());

	async function save(body: Operations['editBook']['body']) {
		if (busy) {
			return;
		}

		busy = true;
		problem = undefined;

		try {
			ondone(await ask('editBook', { path: { id: book.id }, body }));
		} catch (error) {
			problem = error;

			if (atName) {
				// The mistake must be on the page before the focus moves.
				await tick();
				nameField?.focus();
			}
		} finally {
			busy = false;
		}
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		void save({ series: { name, number } });
	}
</script>

<form method="post" onsubmit={submit}>
	<p>This changes only what Almagest shows. Your files stay as they are.</p>
	<Field
		label="Series"
		name="series"
		autocomplete="off"
		suggestions={known.data?.items.map((entry) => entry.name) ?? []}
		error={atName ? explain(problem) : undefined}
		bind:value={name}
		bind:this={nameField}
	/>
	<Field label="Number in the series" name="number" autocomplete="off" hint="For example 2 or 2.5. It can stay empty." bind:value={number} />
	{#if problem && !atName}
		<Notice kind="danger">{explain(problem)}</Notice>
	{/if}
	<div class="actions">
		<Button kind="primary" type="submit" {busy}>Save</Button>
		<Button {busy} onclick={() => save({ series: null })}>No series</Button>
		<Button onclick={() => ondone()}>Cancel</Button>
	</div>
	{#if book.seriesByHand}
		<p>You have set this series by hand. The one from the file comes back with the next scan.</p>
		<div><Button {busy} onclick={() => save({ seriesFromFile: true })}>Use the series from the file</Button></div>
	{/if}
</form>

<style>
	form {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		max-width: 28rem;
	}

	p {
		margin: 0;
		color: var(--text-muted);
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
</style>
