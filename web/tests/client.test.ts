import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ask, onSignInNeeded, Problem } from '../src/lib/api/client';

const fetched = vi.fn<(address: string, options: RequestInit) => Promise<Response>>();

// A problem as the server sends it. The texts are different from the real ones on purpose, because nobody may compare them.
function problem(status: number, name: string, headers: Record<string, string> = {}) {
	const body = { type: 'urn:almagest:problem:' + name, title: 'Some title', status, detail: 'Some detail' };

	return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/problem+json', ...headers } });
}

function json(value: unknown, status = 200) {
	return new Response(JSON.stringify(value), { status, headers: { 'Content-Type': 'application/json' } });
}

// The problem that a call ends with. A call that works is a mistake here.
async function failure(call: Promise<unknown>): Promise<Problem> {
	const error = await call.then(
		() => new Error('the call worked'),
		(reason: unknown) => reason
	);

	expect(error).toBeInstanceOf(Problem);

	return error as Problem;
}

beforeEach(() => {
	fetched.mockReset();
	vi.stubGlobal('fetch', fetched);
});

afterEach(() => {
	onSignInNeeded(() => {});
	vi.unstubAllGlobals();
});

describe('a request', () => {
	it('reads without a body and without the extra header', async () => {
		fetched.mockResolvedValue(json({ items: [] }));

		expect(await ask('listLibraries')).toEqual({ items: [] });
		const [address, options] = fetched.mock.calls[0];

		expect(address).toBe('/api/v1/libraries');
		expect(options.method).toBe('GET');
		expect(options.body).toBeUndefined();
		expect(new Headers(options.headers).has('X-Almagest-CSRF')).toBe(false);
		expect(new Headers(options.headers).has('Content-Type')).toBe(false);
	});

	it('puts ids and questions into the address safely', async () => {
		fetched.mockImplementation(async () => json({}));
		await ask('getBook', { path: { id: 'a/b?c d' } });
		await ask('listBooks', { query: { library: 'x&y', author: undefined, limit: 60 } });
		await ask('listBooks', { query: {} });

		expect(fetched.mock.calls.map(([address]) => address)).toEqual([
			'/api/v1/books/a%2Fb%3Fc%20d',
			'/api/v1/books?library=x%26y&limit=60',
			'/api/v1/books'
		]);
	});

	it('sends a change as JSON with the extra header', async () => {
		fetched.mockResolvedValue(json({ id: 'u' }, 201));
		await ask('logIn', { body: { username: 'anna', password: 'pä"ss' } });
		const [address, options] = fetched.mock.calls[0];
		const headers = new Headers(options.headers);

		// Nothing that somebody typed is in the address.
		expect(address).toBe('/api/v1/auth/login');
		expect(options.method).toBe('POST');
		expect(options.body).toBe('{"username":"anna","password":"pä\\"ss"}');
		expect(headers.get('Content-Type')).toBe('application/json');
		expect(headers.get('X-Almagest-CSRF')).toBeTruthy();
	});

	it('has the extra header also when a change has no body', async () => {
		fetched.mockImplementation(async () => new Response(null, { status: 204 }));

		expect(await ask('logOut')).toBeUndefined();
		expect(await ask('deleteCredential', { path: { id: 'c1' } })).toBeUndefined();

		for (const [, options] of fetched.mock.calls) {
			expect(new Headers(options.headers).get('X-Almagest-CSRF')).toBeTruthy();
		}
	});

	it('takes 202 without a body', async () => {
		fetched.mockResolvedValue(new Response(null, { status: 202 }));

		expect(await ask('stopScan')).toBeUndefined();
	});
});

describe('a mistake', () => {
	it('has the short name of its type', async () => {
		fetched.mockResolvedValue(problem(422, 'folder-place'));
		const error = await failure(ask('listFolders', { body: { path: '/etc' } }));

		expect(error).toMatchObject({ kind: 'folder-place', status: 422, detail: 'Some detail', retryAfter: null });
	});

	it('knows how long to wait', async () => {
		fetched.mockResolvedValue(problem(429, 'too-many-tries', { 'Retry-After': '840' }));

		expect(await failure(ask('logIn', { body: { username: 'a', password: 'b' } }))).toMatchObject({ kind: 'too-many-tries', retryAfter: 840 });
	});

	it('is "no-answer" when the server cannot be reached', async () => {
		fetched.mockRejectedValue(new TypeError('Failed to fetch'));

		expect(await failure(ask('getHome'))).toMatchObject({ kind: 'no-answer', status: 0 });
	});

	// A proxy in front of Almagest sends its own page when Almagest is off.
	it.each([
		['an error page of a proxy', new Response('<h1>Bad gateway</h1>', { status: 502, headers: { 'Content-Type': 'text/html' } })],
		['a page instead of JSON', new Response('<h1>Sign in to the Wi-Fi</h1>', { status: 200, headers: { 'Content-Type': 'text/html' } })],
		['JSON that ends too early', new Response('{"items":[', { status: 200, headers: { 'Content-Type': 'application/json' } })]
	])('is "no-answer" for %s', async (_, response) => {
		fetched.mockResolvedValue(response);

		expect(await failure(ask('getHome'))).toMatchObject({ kind: 'no-answer', status: response.status });
	});

	it('leaves a cancelled call as it is', async () => {
		const stop = new DOMException('stopped', 'AbortError');
		fetched.mockRejectedValue(stop);

		await expect(ask('getHome', {}, new AbortController().signal)).rejects.toBe(stop);
	});
});

describe('a sign-in that is needed', () => {
	it.each(['sign-in-needed', 'setup-needed'] as const)('%s is told to the page, and the call still fails', async (kind) => {
		const told = vi.fn();
		onSignInNeeded(told);
		fetched.mockResolvedValue(problem(401, kind));

		expect((await failure(ask('getHome'))).kind).toBe(kind);
		expect(told.mock.calls).toEqual([[kind]]);
	});

	it('is not told for other mistakes', async () => {
		const told = vi.fn();
		onSignInNeeded(told);
		fetched.mockResolvedValue(problem(403, 'wrong-password'));
		await failure(ask('logIn', { body: { username: 'a', password: 'b' } }));

		expect(told).not.toHaveBeenCalled();
	});
});

// Nothing runs this. "npm run check" is red when one of these lines is no mistake for TypeScript any more.
export function mistakes() {
	// @ts-expect-error a book needs its id
	ask('getBook');
	// @ts-expect-error the field is called username
	ask('logIn', { body: { user: 'anna', password: 'x' } });
	// @ts-expect-error there is no order by colour
	ask('listBooks', { query: { order: 'colour' } });
	// @ts-expect-error this address takes nothing
	ask('getHome', { body: {} });
	// @ts-expect-error there is no such address
	ask('deleteEverything');
}
