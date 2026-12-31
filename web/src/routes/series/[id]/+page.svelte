<script lang="ts">
	import { page } from '$app/state';
	import Collection from '#lib/books/Collection.svelte';
</script>

<Collection kind="series" id={page.params.id ?? ''} />
