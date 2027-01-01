<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { session } from '#lib/api/session.svelte.js';
	import type { Copy, File as BookFile } from '#lib/api/types.js';
	import Button from '#lib/ui/Button.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import { size } from '#lib/ui/words.js';

	let { file, format }: { file: BookFile; format: string } = $props();

	let copy = $state(untrack(() => file.copy));
	let starting = $state(false);
	let error = $state('');
	let announcement = $state('');
	let request: AbortController | undefined;
	let timer: ReturnType<typeof setTimeout> | undefined;

	const address = $derived('/api/v1/files/' + encodeURIComponent(file.id) + '/download');
	const label = $derived(`Download ${format} (${size(file.size)})`);

	const warning = $derived.by(() => {
		switch (copy.reason) {
			case 'storage-off':
				return 'The storage with this book does not answer. Try again when it is connected.';
			case 'no-space':
				return session.isOwner
					? 'The server has no room for a copy of this book. Free some space on its data disk.'
					: 'The server has no room for a copy of this book. Tell the owner of the server.';
			case 'file-changed':
				return 'The file changed since the last scan. Scan the library, then try again.';
			case 'file-missing':
				return 'The file is not in its folder any more.';
			default:
				return 'The copy did not work. The log of the server has the reason.';
		}
	});

	// The book was loaded again, so its news about the copy counts. While we ask ourselves, our own answers are newer.
	$effect(() => {
		const saved = file.copy;

		if (request) {
			return;
		}

		untrack(() => {
			copy = saved;
			error = '';

			if (copy.state === 'COPYING') {
				announcement = 'Copying the book to this server began.';
				request = new AbortController();
				poll(file.id, request, false);
			}
		});
	});

	onDestroy(() => {
		clearTimeout(timer);
		request?.abort();
	});

	// One question at a time: request is set from the click until the copy has ended.
	function start() {
		if (request) {
			return;
		}

		error = '';
		starting = true;
		announcement = '';
		request = new AbortController();
		void askCopy('startCopy', file.id, request, true);
	}

	function poll(id: string, controller: AbortController, downloadWhenReady: boolean) {
		timer = setTimeout(() => void askCopy('getCopy', id, controller, downloadWhenReady), 1000);
	}

	async function askCopy(action: 'startCopy' | 'getCopy', id: string, controller: AbortController, downloadWhenReady: boolean) {
		try {
			const next = await ask(action, { path: { id } }, controller.signal);

			if (controller.signal.aborted) {
				return;
			}

			const wasCopying = copy.state === 'COPYING';
			copy = next;
			starting = false;

			if (copy.state === 'COPYING') {
				if (!wasCopying) {
					announcement = 'Copying the book to this server began.';
				}

				poll(id, controller, downloadWhenReady);
				return;
			}

			request = undefined;

			if (wasCopying || copy.state === 'READY') {
				announcement = copy.state === 'READY' ? 'The book is ready to download.' : 'Copying the book ended.';
			}

			// The person asked for the book, so it comes by itself. When the browser blocks that, the link on the page is still there.
			if (copy.state === 'READY' && downloadWhenReady) {
				const link = document.createElement('a');
				link.href = address;
				link.download = '';
				document.body.append(link);
				link.click();
				link.remove();
			}
		} catch (problem) {
			if (controller.signal.aborted) {
				return;
			}

			request = undefined;
			starting = false;
			error = explain(problem);

			if (copy.state === 'COPYING') {
				announcement = 'Checking the copy stopped.';
			}
		}
	}
</script>

<div class="download">
	<div class="status" role="status">{announcement}</div>
	{#if error}
		<Notice kind="danger">
			{error}
			{#snippet action()}
				<Button onclick={start}>Try again</Button>
			{/snippet}
		</Notice>
	{:else if copy.state === 'READY'}
		<div><Button kind="primary" href={address} download>{label}</Button></div>
	{:else if copy.state === 'FAILED'}
		<Notice kind="warning">
			{warning}
			{#snippet action()}
				<Button busy={starting} onclick={start}>Try again</Button>
			{/snippet}
		</Notice>
	{:else}
		<div><Button kind="primary" busy={starting || copy.state === 'COPYING'} onclick={start}>{label}</Button></div>
		{#if copy.state === 'COPYING'}
			<div class="copy">
				<p class="overline">While a book is fetched</p>
				<p>Fetching the book from its storage &middot; {size(copy.copied)} of {size(file.size)}</p>
				<progress aria-label={`Fetching the ${format} file`} max={file.size || 1} value={file.size ? copy.copied : undefined}></progress>
				<p>This happens once.</p>
			</div>
		{:else}
			<p>Not on this server yet. It is copied from its storage first.</p>
		{/if}
	{/if}
</div>

<style>
	.copy {
		display: grid;
		gap: var(--space-2);
		max-width: 46rem;
		padding: .8rem 1rem;
		border: 1px solid var(--border-control);
		border-radius: 18px;
		background: var(--surface-glass);
	}

	.overline { text-transform: uppercase; letter-spacing: .14em; font-size: var(--text-overline); }

	.download {
		--button-primary-fill: linear-gradient(var(--primary-top), var(--primary-bottom));
		--button-primary-shadow: 0 0 34px var(--glow-warm);
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-2);
	}

	p {
		margin: 0;
		color: var(--text-muted);
	}

	progress {
		width: 100%;
		max-width: 28rem;
		accent-color: var(--accent);
	}

	.status {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
	}
</style>
