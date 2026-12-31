<script lang="ts">
	import type { Snippet } from 'svelte';
	import Icon from './Icon.svelte';

	let { kind = 'info', children, action }: {
		kind?: 'info' | 'warning' | 'danger';
		children: Snippet;
		action?: Snippet;
	} = $props();

	const icons = { info: 'info', warning: 'triangle-alert', danger: 'circle-alert' } as const;
</script>

<div class={kind} role={kind === 'danger' ? 'alert' : undefined}>
	<div class="message">
		<Icon name={icons[kind]} />
		<div class="text">{@render children()}</div>
	</div>
	{#if action}
		{@render action()}
	{/if}
</div>

<style>
	.info, .warning, .danger {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		padding: var(--space-3);
		border: 1px solid var(--notice-edge);
		border-radius: var(--radius-md);
		background: var(--surface);
		color: var(--text);
	}

	.info {
		--notice-edge: var(--link);
	}

	.warning {
		--notice-edge: var(--warning);
	}

	.danger {
		--notice-edge: var(--danger);
	}

	.message {
		display: flex;
		flex: 1 1 auto;
		align-items: flex-start;
		gap: var(--space-2);
		min-width: 0;
	}

	.text {
		min-width: 0;
		overflow-wrap: anywhere;
	}
</style>
