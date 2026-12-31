<script lang="ts">
	let { label = 'Loading' }: { label?: string } = $props();
</script>

<div role="status"><span>{label}</span></div>

<style>
	span {
		color: var(--text-muted);
		/* Most answers come faster than this delay. Then the word never appears, and nothing flickers. */
		animation: show var(--dur-fast) steps(1, jump-start) var(--dur-slow) both;
	}

	@keyframes show {
		from { visibility: hidden; }
		to { visibility: visible; }
	}
</style>
