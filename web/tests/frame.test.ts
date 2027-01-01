import { createRawSnippet } from 'svelte';
import { render } from 'svelte/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

// The state of the app. Each test sets what it needs.
const mocked = vi.hoisted(() => ({
	page: { status: 200, url: new URL('http://host/'), route: { id: '/' as string | null } },
	session: { state: 'signed-in', isOwner: true, user: { id: 'u', username: 'anna', role: 'owner' }, start: vi.fn(), signOut: vi.fn() },
	theme: { name: 'celestial', start: vi.fn(), choose: vi.fn() },
	live: { version: 0, scan: null, start: vi.fn(), stop: vi.fn() }
}));

vi.mock('$app/state', () => ({ page: mocked.page }));
vi.mock('../src/lib/api/session.svelte', () => ({ session: mocked.session }));
vi.mock('../src/lib/api/live.svelte', () => ({ live: mocked.live }));
vi.mock('../src/lib/ui/theme.svelte', () => ({ theme: mocked.theme }));

import Button from '../src/lib/ui/Button.svelte';
import Field from '../src/lib/ui/Field.svelte';
import Icon from '../src/lib/ui/Icon.svelte';
import Menu from '../src/lib/ui/Menu.svelte';
import Notice from '../src/lib/ui/Notice.svelte';
import Page from '../src/lib/ui/Page.svelte';
import Layout from '../src/routes/+layout.svelte';
import Settings from '../src/routes/settings/+page.svelte';
import Appearance from '../src/routes/settings/appearance/+page.svelte';

// A small piece of page to put inside a component.
const text = (html: string) => createRawSnippet(() => ({ render: () => `<span>${html}</span>` }));
const layout = () => render(Layout, { props: { children: text('the page') } }).body;

beforeEach(() => {
	mocked.session.state = 'signed-in';
	mocked.page.url = new URL('http://host/');
	mocked.theme.name = 'celestial';
});

describe('the menu', () => {
	const links = (body: string) => [...body.matchAll(/<a [^>]*href="([^"]*)"[^>]*>/g)];

	it('leads to the four places', () => {
		const { body } = render(Menu);

		expect(links(body).map(([, href]) => href)).toEqual(['/', '/books', '/search', '/settings']);
		expect(body).toMatch(/<nav[^>]*aria-label="Main"/);

		for (const name of ['Home', 'Library', 'Search', 'Settings']) {
			expect(body).toContain(name);
		}
	});

	it.each([
		['/', '/'],
		['/books', '/books'],
		['/library/abc', '/books'],
		['/book/abc', '/books'],
		['/series/abc', '/books'],
		['/authors', '/books'],
		['/search', '/search'],
		['/settings/readers', '/settings'],
		['/somewhere', undefined]
	])('marks for %s the place %s', (path, place) => {
		mocked.page.url = new URL('http://host' + path);
		const marked = links(render(Menu).body).filter(([tag]) => /aria-current="(?:page|location)"/.test(tag));

		expect(marked.map(([, href]) => href)).toEqual(place ? [place] : []);
	});
});

describe('the frame', () => {
	it('has a way past the menu, the menu and the page', () => {
		const body = layout();

		expect(body.indexOf('href="#content"')).toBeGreaterThan(-1);
		expect(body.indexOf('href="#content"')).toBeLessThan(body.indexOf('<nav'));
		expect(body).toMatch(/<main[^>]*id="content"[^>]*tabindex="-1"/);
		expect(body).toContain('the page');
	});

	// Without a sign-in, a menu would lead nowhere.
	it.each(['starting', 'setup', 'signed-out', 'unreachable', 'proxy'])('shows no menu and no page in the state %s', (state) => {
		mocked.session.state = state;
		const body = layout();

		expect(body).not.toContain('<nav');
		expect(body).not.toContain('the page');
		expect(body).toMatch(/<main/);
	});

	it('says what to do when the server does not answer', () => {
		mocked.session.state = 'unreachable';
		const body = layout();

		expect(body).toContain('Almagest does not answer');
		expect(body).toContain('Try again');
	});

	it('names the setting when a proxy is not known', () => {
		mocked.session.state = 'proxy';

		expect(layout()).toContain('server.trusted_proxies');
	});
});

describe('the building blocks', () => {
	it('hides icons from screen readers', () => {
		const { body } = render(Icon, { props: { name: 'house' } });

		expect(body).toMatch(/<svg[^>]*aria-hidden="true"/);
		expect(body).toMatch(/<path d="M15 21/);
	});

	it('has a page with one title in both places', () => {
		const { head, body } = render(Page, { props: { title: 'A & B', children: text('inside') } });

		expect(head).toContain('<title>A &amp; B - Almagest</title>');
		expect(body.match(/<h1[^>]*>([^<]*)</)?.[1]).toBe('A &amp; B');
		expect(body).toContain('inside');
	});

	it('has a button that sends no form by accident', () => {
		expect(render(Button, { props: { children: text('Go') } }).body).toMatch(/<button[^>]*type="button"/);
		expect(render(Button, { props: { type: 'submit', children: text('Go') } }).body).toMatch(/<button[^>]*type="submit"/);
	});

	// A disabled button would lose the focus of the keyboard in the middle of its work.
	it('has a busy button that can still be reached', () => {
		const { body } = render(Button, { props: { busy: true, children: text('Go') } });

		expect(body).toContain('aria-disabled="true"');
		expect(body).not.toMatch(/ disabled/);
	});

	it('has a link that looks like a button', () => {
		const { body } = render(Button, { props: { href: '/books', children: text('Go') } });

		expect(body).toMatch(/<a[^>]*href="\/books"/);
		expect(body).not.toContain('<button');
	});

	it('connects a field with its name, its help and its mistake', () => {
		const props = { label: 'User name', name: 'username', autocomplete: 'username' as const, hint: 'Letters only', error: 'Too short', value: '<b>' };
		const { body } = render(Field, { props });
		const input = body.match(/<input[^>]*>/)?.[0] ?? '';
		const id = input.match(/ id="([^"]+)"/)?.[1];
		const described = input.match(/aria-describedby="([^"]+)"/)?.[1].split(' ') ?? [];

		expect(body).toContain(`for="${id}"`);
		expect(input).toContain('name="username"');
		expect(input).toContain('autocomplete="username"');
		expect(input).toContain('aria-invalid="true"');
		expect(input).toContain('value="&lt;b');
		expect(described).toHaveLength(2);

		for (const [i, words] of ['Letters only', 'Too short'].entries()) {
			expect(body).toMatch(new RegExp(`id="${described[i]}"[^>]*>[^]*?${words}`));
		}
	});

	it('says nothing about a mistake when there is none', () => {
		const { body } = render(Field, { props: { label: 'Code', name: 'code', autocomplete: 'off' as const, value: '' } });

		expect(body).not.toContain('aria-invalid="true"');
		expect(body).not.toContain('aria-describedby');
	});

	it('hides a password and can show it', () => {
		const { body } = render(Field, { props: { label: 'Password', name: 'password', type: 'password', autocomplete: 'current-password' as const, value: '' } });

		expect(body).toMatch(/<input[^>]*type="password"/);
		expect(body).toMatch(/<button[^>]*type="button"[^>]*aria-pressed="false"/);
		expect(body).toContain('Show password');
	});

	it('reads only mistakes aloud at once', () => {
		const notice = (kind: 'info' | 'warning' | 'danger') => render(Notice, { props: { kind, children: text('words') } }).body;

		expect(notice('danger')).toContain('role="alert"');
		expect(notice('warning')).not.toContain('role="alert"');
		expect(notice('info')).toContain('words');
	});
});

describe('the settings', () => {
	it('offers the four themes and marks the chosen one', () => {
		mocked.theme.name = 'amoled';
		const { body } = render(Appearance);
		const radios = [...body.matchAll(/<input[^>]*type="radio"[^>]*>/g)].map(([tag]) => tag);

		expect(radios.map((tag) => tag.match(/value="([^"]*)"/)?.[1])).toEqual(['celestial', 'amoled', 'parchment', 'system']);
		expect(radios.filter((tag) => / checked/.test(tag)).map((tag) => tag.match(/value="([^"]*)"/)?.[1])).toEqual(['amoled']);
		expect(new Set(radios.map((tag) => tag.match(/ name="([^"]*)"/)?.[1])).size).toBe(1);
		expect(body).toMatch(/<fieldset[^]*<legend/);
	});

	it('says who is signed in and has a way out', () => {
		const { body } = render(Settings);

		expect(body).toContain('anna');
		expect(body).toContain('Sign out');
	});
});
