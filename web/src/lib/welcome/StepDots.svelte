<script lang="ts">
	let { step }: { step: 1 | 2 } = $props();
</script>

<div class="dots" role="img" aria-label={`Step ${step} of 2`}>
	<i class="on"></i><span></span><i class={[step === 2 && 'on']}></i>
</div>

<style>
	.dots { display: flex; align-items: center; justify-content: center; margin-block: .5rem; }
	i { width: 9px; height: 9px; border-radius: 50%; background: var(--border-control); }
	i.on { background: var(--accent); box-shadow: 0 0 14px 3px var(--glow-warm); }
	span { width: 44px; height: 1px; background: var(--border-control); }
</style>
