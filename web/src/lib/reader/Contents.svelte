<script lang="ts">
	import { onMount, tick } from 'svelte';
	import Button from '#lib/ui/Button.svelte';
	import type { ContentsItem } from './epub-view.svelte.js';
	import Sheet from './Sheet.svelte';

	type Target = string | number | { fraction: number };
	let { items, fraction, current, chapterAt, open, close }: {
		items: ContentsItem[];
		fraction: number;
		current: string | number;
		chapterAt: (fraction: number) => string;
		open: (target: Target) => void;
		close: () => void;
	} = $props();

	const id = $props.id();
	let percent = $state(0);
	const preview = $derived([percent + ' %', chapterAt(percent / 100)].filter(Boolean).join(' \u00b7 '));
	let tree: HTMLElement;
	const branches = new Set<ContentsItem>();
	let expanded = $state<Set<ContentsItem>>(new Set());

	function currentBranch(items: ContentsItem[]): boolean {
		for (const item of items) {
			if (item.target === current || currentBranch(item.children)) {
				if (item.children.length) branches.add(item);
				return true;
			}
		}
		return false;
	}

	onMount(async () => {
		percent = Math.round(fraction * 100);
		currentBranch(items);
		expanded = new Set(branches);
		await tick();
		tree.querySelector('[aria-current="location"]')?.scrollIntoView({ block: 'nearest' });
	});

	function toggle(item: ContentsItem): void {
		const next = new Set(expanded);
		if (next.has(item)) next.delete(item);
		else next.add(item);
		expanded = next;
	}
</script>

{#snippet list(entries: ContentsItem[])}
	<ul>
		{#each entries as item (item)}
			<li>
				<div class="entry">
					{#if item.target !== null}
						<button type="button" aria-current={item.target === current ? 'location' : undefined}
							onclick={() => { if (item.target !== null) open(item.target); }}>{item.label}</button>
					{:else}<span>{item.label}</span>{/if}
					{#if item.children.length}
						<button type="button" class="branch" aria-label={(expanded.has(item) ? 'Collapse ' : 'Expand ') + item.label}
							aria-expanded={expanded.has(item)} onclick={() => toggle(item)}>{expanded.has(item) ? '\u2212' : '+'}</button>
					{/if}
				</div>
				{#if expanded.has(item)}{@render list(item.children)}{/if}
			</li>
		{/each}
	</ul>
{/snippet}

<Sheet title="Contents" side {close}>
	<label for={id}>Go to</label>
	<!-- Moving the slider changes nothing in the book. Otherwise a wrong touch would lose the place. -->
	<input {id} type="range" min="0" max="100" aria-valuetext={preview} bind:value={percent} />
	<div class="go">
		<span aria-hidden="true">{preview}</span>
		<Button onclick={() => open({ fraction: percent / 100 })}>Open</Button>
	</div>
	<nav aria-label="Chapters" bind:this={tree}>
		{@render list(items)}
	</nav>
</Sheet>

<style>
	label { font-weight: 600; }
	.go { display: flex; align-items: center; justify-content: space-between; gap: var(--space-3); color: var(--text-muted); }
	.go span { min-width: 0; }
	input { width: 100%; min-height: 44px; accent-color: var(--accent); }
	nav { margin-block-start: .75rem; overflow: auto; max-block-size: calc(100dvh - 14rem); }
	ul { margin: 0; padding: 0; list-style: none; }
	li ul { padding-inline-start: .75rem; }
	.entry { display: flex; align-items: center; }
	button { flex: 1; text-align: start; min-height: 44px; min-width: 0; padding: .3rem .5rem; border: 0; border-radius: var(--radius-md); background: transparent; color: inherit; overflow-wrap: anywhere; cursor: pointer; }
	button[aria-current] { background: var(--selection-glass); color: var(--accent-strong); }
	.branch { flex: 0 0 44px; text-align: center; }
</style>
