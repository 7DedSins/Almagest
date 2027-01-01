<script lang="ts">
	import { ask } from '#lib/api/client.js';
	import { explain } from '#lib/api/explain.js';
	import { load } from '#lib/api/loader.svelte.js';
	import { session } from '#lib/api/session.svelte.js';
	import Card from '#lib/settings/Card.svelte';
	import Button from '#lib/ui/Button.svelte';
	import Loading from '#lib/ui/Loading.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import NotFound from '#lib/ui/NotFound.svelte';
	import Page from '#lib/ui/Page.svelte';
	import Tag from '#lib/ui/Tag.svelte';
	import { resolve } from '$app/paths';
	import Setting from '#lib/settings/Setting.svelte';
	import { count } from '#lib/ui/words.js';

	const server = load((signal) => session.isOwner ? ask('getServer', {}, signal) : Promise.resolve(undefined));

	const endless = $derived.by(() => {
		const number = server.data?.apiKeysWithoutEnd ?? 0;

		if (!server.data?.apiKeys) return 'Nobody has made a key yet.';
		if (!number) return 'Every key has an end date.';

		return count(number, 'key') + (number === 1 ? ' has no end date.' : ' have no end date.');
	});
</script>

{#if session.isOwner}
	<Page title="Security">
		{#snippet lead()}See the connection and sign-ins for this server.{/snippet}
		{#if server.problem}
			<Notice kind="danger">{explain(server.problem)}
				{#snippet action()}<Button busy={server.busy} onclick={() => server.run()}>Try again</Button>{/snippet}
			</Notice>
		{:else if !server.data}
			<Loading />
		{/if}
		{#if server.data}
			<Card>
				<Setting name="Connection" description={server.data.https ? 'This page uses HTTPS.' : 'Use HTTP only at home or over a VPN.'}>
					<Tag tone={server.data.https ? 'good' : 'warning'}>{server.data.https ? 'HTTPS' : 'HTTP'}</Tag>
				</Setting>
				<Setting name="First account" description="The first account has already been made."><Tag tone="good">Closed</Tag></Setting>
				<Setting name="Signed in" description="This counts browsers and apps for all people.">
					<strong>{count(server.data.signIns)}</strong> <Button href={resolve('/settings/devices')}>Your devices</Button>
				</Setting>
				<Setting name="API keys" description={endless}>
					<strong>{count(server.data.apiKeys)}</strong> <Button href={resolve('/settings/keys')}>Your API keys</Button>
				</Setting>
				<Setting name="Refused tries" description="This counts refused sign-ins in the last 15 minutes."><strong>{count(server.data.refusedSignIns)}</strong></Setting>
				<Setting name="Reverse proxy" description="These are the addresses configured as trusted."><Tag>{server.data.trustedProxies ? count(server.data.trustedProxies, 'trusted address', 'trusted addresses') : 'Not used'}</Tag></Setting>
				<Setting name="Your books" description="Almagest never changes, moves or deletes your books."><Tag tone="good">Read only</Tag></Setting>
			</Card>
		{/if}
	</Page>
{:else}
	<NotFound />
{/if}
