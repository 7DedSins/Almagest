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
	const devices = load((signal) => ask('listCredentials', {}, signal));
	const items = $derived(devices.data?.items.filter(({ kind }) => kind === 'session' || kind === 'app_token') ?? []);
</script>

<Page title="Devices">
	{#snippet lead()}See which browsers and apps are signed in to your account.{/snippet}
	<Card>
		{#if devices.problem}
			<Notice kind="danger">
				{explain(devices.problem)}
				{#snippet action()}<Button busy={devices.busy} onclick={() => devices.run()}>Try again</Button>{/snippet}
			</Notice>
		{:else if !devices.data}
			<Loading />
		{/if}
		{#if devices.data}<DeviceList {items} empty="No devices yet." onchange={() => devices.run()} />{/if}
	</Card>
</Page>
