<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import DeviceList from '#lib/settings/DeviceList.svelte';
	import Card from '#lib/settings/Card.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Page from '#lib/ui/Page.svelte';
	import AppPassword from '#lib/settings/AppPassword.svelte';
	const devices = load((signal) => ask('listCredentials', {}, signal));
	const items = $derived(devices.data?.items.filter(({ kind }) => kind === 'app_password') ?? []);
</script>

<Page title="E-reader apps">
	{#snippet lead()}Give an e-reader app its own password to open your catalog.{/snippet}
	<Card><AppPassword onchange={() => devices.run()} /></Card>
	<Card>
		{#if devices.problem}
			<Notice kind="danger">
				{explain(devices.problem)}
				{#snippet action()}<Button busy={devices.busy} onclick={() => devices.run()}>Try again</Button>{/snippet}
			</Notice>
		{:else if !devices.data}
			<Loading />
		{/if}
		{#if devices.data}<DeviceList {items} empty="No app passwords yet." onchange={() => devices.run()} />{/if}
	</Card>
</Page>
