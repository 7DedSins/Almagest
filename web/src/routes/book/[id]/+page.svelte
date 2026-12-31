<script lang="ts">
	import { page } from '$app/state';
	import BookView from '#lib/books/BookView.svelte';
</script>

<!-- With key, another book begins with an empty page. Otherwise the old book would stay until the new one is there. -->
{#key page.params.id}
	<BookView id={page.params.id ?? ''} />
{/key}
