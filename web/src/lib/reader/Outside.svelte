<script lang="ts">
	import Sheet from './Sheet.svelte';
	let { address, close }: { address: string; close: () => void } = $props();
</script>

<Sheet title="This link leads out of the book" {close}>
	<p>{address}</p>
</Sheet>
