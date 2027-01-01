<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { explain } from '#lib/api/explain.js';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import StepDots from '#lib/welcome/StepDots.svelte';
	import { FolderChoice } from './folder-choice.svelte';

	let { ondone, first = false }: { ondone?: () => void; first?: boolean } = $props();

	const choice = new FolderChoice();
	let folderHeading: HTMLParagraphElement | undefined = $state();
	let nameField: ReturnType<typeof Field> | undefined = $state();
	let nameError = $state('');

	onMount(() => {
		void choice.start();
	});

	async function browse(question: () => Promise<void>) {
		const previous = choice.list;
		await question();

		// The button for the folder we just entered is gone from the new list.
		if (choice.list && choice.list !== previous) {
			await tick();
			folderHeading?.focus();
		}
	}

	async function use(event: SubmitEvent) {
		event.preventDefault();

		if (choice.busy) {
			return;
		}

		if (!choice.name.trim()) {
			nameError = 'Enter a name for this library.';
			await tick();
			nameField?.focus();

			return;
		}

		nameError = '';

		if (await choice.use()) {
			ondone?.();
		}
	}
</script>

<section class={[first && 'first']}>
	<h2>Where are your books?</h2>
	{#if first}
		<p>Almagest only reads this folder. It never changes it.</p>
	{:else}
		<p>Choose a folder. Books in the folders below it are found too. Almagest only reads. It never changes, moves or deletes your files.</p>
	{/if}

	{#if choice.problem}
		<Notice kind="danger">{explain(choice.problem)}</Notice>
	{/if}

	{#if choice.nothingConnected}
		<p>No folder with books is connected yet. Add your books under <code>volumes</code> for Almagest in <code>compose.yaml</code>:</p>
		<code class="command">{'volumes:\n  - /path/to/your/books:/library:ro'}</code>
		<p>Replace <code>/path/to/your/books</code> with the path to your books. Then run:</p>
		<code class="command">docker compose up -d</code>
		<div><Button busy={choice.busy} onclick={() => browse(() => choice.start())}>Look again</Button></div>
	{:else if choice.list}
		<p class="path" tabindex="-1" bind:this={folderHeading}>
			{choice.list.path ? `Open folder: ${choice.list.path}` : 'Folders you can use'}
		</p>
		{#if choice.canGoUp}
			<div><Button busy={choice.busy} onclick={() => browse(() => choice.up())}><Icon name="arrow-left" /> Up</Button></div>
		{/if}
		{#if choice.list.folders.length === 0}
			<p class="muted">There are no other folders in here. Books themselves are not shown in this list.</p>
		{:else}
			<ul role="list">
				{#each choice.list.folders as folder (folder.path)}
					<li>
						<Button busy={choice.busy} onclick={() => browse(() => choice.open(folder.path))}>
							<Icon name="folder" />
							<span>{folder.name}</span>
						</Button>
					</li>
				{/each}
			</ul>
		{/if}
		{#if choice.list.more}
			<p>There are more than 1,000 folders here. Only the first ones are shown.</p>
		{/if}
		{#if choice.list.path}
			<form method="post" onsubmit={use}>
				<Field label="Name of the library" name="library-name" autocomplete="off" bind:value={choice.name} bind:this={nameField} error={nameError || undefined} required />
				<div><Button kind="primary" type="submit" busy={choice.busy}>Use this folder</Button></div>
			</form>
		{/if}
	{:else if choice.problem && !choice.busy}
		<div><Button onclick={() => browse(() => choice.start())}>Look again</Button></div>
	{:else}
		<Loading />
	{/if}
	{#if first}<StepDots step={2} />{/if}
</section>

<style>
	.first {
		width: min(100%, 26rem);
		margin-inline: auto;
		padding-block: clamp(1rem, 8vh, 5rem);
		--field-fill: var(--surface-glass);
		--button-primary-fill: linear-gradient(var(--primary-top), var(--primary-bottom));
		--button-primary-shadow: 0 0 34px var(--glow-warm);
	}

	.first h2, .first h2 + p { text-align: center; }
	.first ul { border: 1px solid var(--border-control); background: var(--surface-glass); padding: .75rem; border-radius: 18px; }

	section, form {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-3);
		overflow-wrap: anywhere;
	}

	h2, p, ul {
		margin: 0;
	}

	.muted {
		color: var(--text-muted);
	}

	.path {
		font-weight: 600;
	}

	ul {
		display: grid;
		gap: var(--space-2);
		padding: 0;
		list-style: none;
	}

	span {
		min-width: 0;
		text-align: start;
	}

	.command {
		padding: var(--space-3);
		border-radius: var(--radius-md);
		background: var(--surface-raised);
		white-space: pre-wrap;
		user-select: all;
	}
</style>
