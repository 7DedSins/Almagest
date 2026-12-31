<script lang="ts">
	import { icons, type IconName } from './icons';

	let { name }: { name: IconName } = $props();
</script>

<svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
	<path d={icons[name]} />
</svg>

<style>
	svg {
		width: 1.25em;
		height: 1.25em;
		flex: none;
	}
</style>
