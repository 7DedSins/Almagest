import { createRawSnippet } from 'svelte';
import { render } from 'svelte/server';
import { describe, expect, it } from 'vitest';
import Card from '../src/lib/settings/Card.svelte';
import Setting from '../src/lib/settings/Setting.svelte';
import { reference } from '../src/lib/api/reference';
import { size } from '../src/lib/ui/words';

const control = createRawSnippet(() => ({ render: () => '<button type="button">Change</button>' }));

describe('settings cards', () => {
	it('shows the setting name and its explanation before its control', () => {
		const { body } = render(Setting, { props: { name: 'Email', description: 'Only you see it.', children: control } });
		expect(body).toMatch(/Email[^]*Only you see it\.[^]*<button[^>]*>Change/);
	});

	it('can hold content with a control', () => {
		expect(render(Card, { props: { children: control } }).body).toContain('>Change</button>');
	});
});

describe('the API list', () => {
	it('keeps the documented body and access for requests that have an example', () => {
		const create = reference.find(({ path, method }) => path === '/api/v1/credentials' && method === 'POST');
		expect(create?.access).toBe('SignedIn');
		expect(create && 'body' in create && JSON.parse(create.body)).toEqual({
			kind: 'api_key', label: 'My reader', rights: ['read'], expiresInDays: 30
		});
		const backup = reference.find(({ path, method }) => path === '/api/v1/backups' && method === 'POST');
		expect(backup?.access).toBe('Owner');
		expect(backup && 'body' in backup).toBe(false);
	});
});

describe('the size of a file', () => {
	it.each([[0, '0 KB'], [1_572_864, '1.5 MB'], [4_294_967_296, '4 GB']])('says %i bytes in a short way', (bytes, text) => {
		expect(size(bytes)).toBe(text);
	});
});
