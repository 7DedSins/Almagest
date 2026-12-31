<script lang="ts">
	import { page } from '$app/state';
	import Collection from '#lib/books/Collection.svelte';
</script>

<Collection kind="author" id={page.params.id ?? ''} />
