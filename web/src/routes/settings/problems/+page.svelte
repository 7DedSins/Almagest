<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import Card from '#lib/settings/Card.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Chip from '#lib/ui/Chip.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import Page from '#lib/ui/Page.svelte';
	import { resolve } from '$app/paths';
	import type { ProblemKind } from '#lib/api/types.js';
	import { count } from '#lib/ui/words.js';

	const kinds: Record<ProblemKind, { label: string; help: string }> = {
		damaged: { label: 'Damaged', help: 'Replace the file and scan again.' },
		locked: { label: 'Locked', help: 'The shop has locked it. Almagest never removes a lock.' },
		'too-large': { label: 'Too large', help: 'Try a smaller copy of the book.' },
		unsupported: { label: 'Unsupported', help: 'Try a copy in a format Almagest can read.' },
		waiting: { label: 'Waiting', help: 'The storage did not answer in time, or the scan is not that far yet. The next scan tries again.' },
		missing: { label: 'Missing', help: 'Check that the storage is connected and the file is still there.' },
		'no-cover': { label: 'No cover', help: 'Add a cover to the book file and scan again.' },
		'no-author': { label: 'No author', help: 'Add an author to the book file and scan again.' }
	};

	let kind = $state<ProblemKind>();
	let after = $state<string>();
	const problems = load((signal) => session.isOwner
		? ask('listProblems', { query: { kind, after } }, signal)
		: Promise.resolve(undefined));

	// The server sends the kinds one after the other, so one page has each kind at most once. Every item of a kind has the same reason.
	const groups = $derived((Object.keys(kinds) as ProblemKind[])
		.map((name) => ({ kind: name, items: problems.data?.items.filter((item) => item.kind === name) ?? [] }))
		.filter(({ items }) => items.length));

	function choose(value?: ProblemKind) {
		kind = value;
		after = undefined;
	}
</script>

{#if session.isOwner}
	<Page title="Problems">
		{#snippet lead()}Find books and files that may need your attention.{/snippet}
		{#if problems.problem}
			<Notice kind="danger">{explain(problems.problem)}
				{#snippet action()}<Button busy={problems.busy} onclick={() => problems.run()}>Try again</Button>{/snippet}
			</Notice>
		{:else if !problems.data}
			<Loading />
		{/if}
		{#if problems.data}
			{#if Object.values(problems.data.counts).some((value) => value > 0)}
				<fieldset>
					<legend class="only-heard">Kind of problem</legend>
					<Chip name="kind" value="" checked={!kind} onchange={() => choose()}>All</Chip>
					{#each Object.entries(kinds) as [key, value] (key)}
						{#if problems.data.counts[key]}
							<Chip name="kind" value={key} checked={kind === key} onchange={() => choose(key as ProblemKind)}>{value.label} ({count(problems.data.counts[key])})</Chip>
						{/if}
					{/each}
				</fieldset>
				{#each groups as group (group.kind)}
					<Card>
						<h2>{kinds[group.kind].label}</h2>
						<p class="muted">{group.items[0].reason} {kinds[group.kind].help}</p>
						<ul role="list">
							{#each group.items as item (item.id)}
								<li>
									{#if item.book}<a href={resolve('/book/[id]', { id: item.book.id })}>{item.book.title}</a>{/if}
									{#if item.path}<span class="muted">{item.path}</span>{/if}
								</li>
							{/each}
						</ul>
					</Card>
				{:else}
					<Card><p>There are no problems of this kind.</p></Card>
				{/each}
				{#if after || problems.data.next}
					<div class="row">
						{#if after}<Button busy={problems.busy} onclick={() => (after = undefined)}>First page</Button>{/if}
						{#if problems.data.next}<Button busy={problems.busy} onclick={() => (after = problems.data?.next ?? undefined)}>Next page</Button>{/if}
					</div>
				{/if}
			{:else}
				<Card><p>No problems. Every book could be read.</p></Card>
			{/if}
		{/if}
	</Page>
{:else}
	<NotFound />
{/if}

<style>
	fieldset, .row { display: flex; flex-wrap: wrap; gap: var(--space-1); min-width: 0; }
	fieldset { margin: 0; padding: 0; border: 0; }
	ul { margin: 0; padding: 0; list-style: none; }
	li { padding-block: var(--space-2); border-top: 1px solid var(--border-subtle); }
	li:last-child { padding-bottom: 0; }
	a { display: flex; align-items: center; width: fit-content; min-width: var(--tap-min); min-height: 1.75rem; color: var(--text); font-weight: 600; text-decoration: none; }
	a:hover { color: var(--accent-strong); text-decoration: underline; }
	.muted { color: var(--text-muted); font-size: var(--text-label); }
</style>
