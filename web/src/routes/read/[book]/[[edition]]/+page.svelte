<script lang="ts">
	import { page } from '$app/state';
	import Reader from '#lib/reader/Reader.svelte';
</script>

{#key page.url.pathname}
	<Reader bookId={page.params.book ?? ''} editionId={page.params.edition} />
{/key}
