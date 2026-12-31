<script lang="ts">
	import { resolve } from '$app/paths';
	import { session } from '#lib/api/session.svelte.js';
	import type { Source } from '#lib/api/types.js';
	import { libraries } from '#lib/library/libraries.svelte.js';
	import Button from '#lib/ui/Button.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import { dateTime } from '#lib/ui/words.js';

	let { sources }: { sources: Source[] } = $props();

	function sentence({ libraryId, state, lastGoodScanAt }: Source): string {
		const name = libraries.nameOf(libraryId);
		const library = name ? `“${name}”` : 'a library';

		switch (state) {
			case 'UNREACHABLE':
				return `The storage of ${library} does not answer.` +
					(lastGoodScanAt ? ` You see the books from the last good scan, ${dateTime(lastGoodScanAt)}.` : '');
			case 'DEGRADED':
				return `Some folders of ${library} could not be read at the last scan.`;
			case 'STALE':
				return `Many files of ${library} were gone at the last scan, so nothing was changed.`;
			case 'NEVER_SCANNED':
				return `${name ? library : 'A library'} was not scanned yet.`;
			case 'OK':
				return '';
		}
	}

	// Two folders of one library with the same trouble give one sentence. The reasons come only when the server sends them, which is for the owner.
	function messages(sources: Source[]): [string, string[]][] {
		const reasons = new Map<string, string[]>();

		for (const source of sources.filter(({ state }) => state !== 'OK')) {
			const text = sentence(source);
			const list = reasons.get(text) ?? [];
			reasons.set(text, source.detail && !list.includes(source.detail) ? [...list, source.detail] : list);
		}

		return [...reasons];
	}

	const notices = $derived(messages(sources));
	const warning = $derived(sources.some(({ state }) => state !== 'OK' && state !== 'NEVER_SCANNED'));
</script>

{#snippet look()}
	<Button href={resolve('/settings/libraries')}>Look at the storage</Button>
{/snippet}

{#if notices.length}
	<Notice kind={warning ? 'warning' : 'info'} action={session.isOwner ? look : undefined}>
		<div class="messages">
			{#each notices as [text, details] (text)}
				<div>
					<p>{text}</p>
					{#each details as detail (detail)}
						<p class="detail">{detail}</p>
					{/each}
				</div>
			{/each}
		</div>
	</Notice>
{/if}

<style>
	.messages {
		display: grid;
		gap: var(--space-2);
	}

	p {
		margin: 0;
	}

	.detail {
		color: var(--text-muted);
		font-size: var(--text-caption);
	}
</style>
