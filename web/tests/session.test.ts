import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocked = vi.hoisted(() => ({ ask: vi.fn(), told: undefined as undefined | ((kind: string) => void) }));

// The class Problem stays the real one. Only the way to the server is replaced.
vi.mock('../src/lib/api/client', async (original) => ({
	...(await original<typeof import('../src/lib/api/client')>()),
	ask: mocked.ask,
	onSignInNeeded: (listener: (kind: string) => void) => (mocked.told = listener)
}));

import { Problem } from '../src/lib/api/client';
import { session } from '../src/lib/api/session.svelte';

const anna = { id: 'u1', username: 'anna', role: 'owner' };
const signIn = { user: anna, credential: { id: 'c1', kind: 'session', label: 'Browser', createdAt: '', lastUsedAt: null, expiresAt: null } };

// The server refuses. The real client also tells the session about a 401, so this does it too.
function refuse(kind: string, status: number) {
	return async () => {
		if (status === 401) {
			mocked.told?.(kind);
		}

		throw new Problem(kind, status, '');
	};
}

beforeEach(async () => {
	mocked.ask.mockReset();
	mocked.ask.mockImplementationOnce(refuse('sign-in-needed', 401));
	await session.start();
	mocked.ask.mockClear();
});

describe('the start', () => {
	it.each([
		['sign-in-needed', 401, 'signed-out'],
		['setup-needed', 401, 'setup'],
		['proxy-not-trusted', 403, 'proxy'],
		['no-answer', 0, 'unreachable'],
		['internal', 500, 'unreachable']
	])('%s gives the state %s %s', async (kind, status, state) => {
		mocked.ask.mockImplementationOnce(refuse(kind, status));
		await session.start();

		expect(session.state).toBe(state);
		expect(session.user).toBeNull();
	});

	it('finds the account of a browser that is signed in', async () => {
		mocked.ask.mockResolvedValueOnce(signIn);
		await session.start();

		expect(mocked.ask.mock.calls[0][0]).toBe('getCurrentSignIn');
		expect(session.state).toBe('signed-in');
		expect(session.user).toEqual(anna);
		expect(session.isOwner).toBe(true);
	});
});

describe('signing in', () => {
	it('names the browser and remembers the account', async () => {
		mocked.ask.mockResolvedValueOnce({ ...signIn, user: { ...anna, role: 'reader' } });
		await session.signIn('anna', 'secret-secret');
		const [name, request] = mocked.ask.mock.calls[0];

		expect(name).toBe('logIn');
		expect(request.body).toMatchObject({ username: 'anna', password: 'secret-secret' });
		expect(request.body.label.length).toBeGreaterThan(0);
		expect(request.body.label.length).toBeLessThanOrEqual(100);
		expect(session.state).toBe('signed-in');
		expect(session.isOwner).toBe(false);
	});

	it('gives a wrong password to the form and stays signed out', async () => {
		mocked.ask.mockImplementationOnce(refuse('wrong-password', 403));

		await expect(session.signIn('anna', 'wrong')).rejects.toMatchObject({ kind: 'wrong-password' });
		expect(session.state).toBe('signed-out');
	});

	it('makes the first account and then signs in with it', async () => {
		mocked.ask.mockResolvedValueOnce(anna).mockResolvedValueOnce(signIn);
		await session.setUp('CODE', 'anna', 'secret-secret');

		expect(mocked.ask.mock.calls.map(([name]) => name)).toEqual(['setUpOwner', 'logIn']);
		expect(mocked.ask.mock.calls[0][1].body).toEqual({ code: 'CODE', username: 'anna', password: 'secret-secret' });
		expect(session.state).toBe('signed-in');
	});

	// The account exists then. Asking for the code again would be a dead end.
	it('shows the sign-in when only the second half of the setup fails', async () => {
		mocked.ask.mockResolvedValueOnce(anna).mockImplementationOnce(refuse('no-answer', 0));
		await session.setUp('CODE', 'anna', 'secret-secret').catch(() => {});

		expect(session.state).toBe('signed-out');
	});

	it('shows the sign-in when somebody else was faster with the setup', async () => {
		mocked.ask.mockImplementationOnce(refuse('setup-done', 409));
		await session.setUp('CODE', 'anna', 'secret-secret').catch(() => {});

		expect(session.state).toBe('signed-out');
	});
});

describe('the end', () => {
	beforeEach(async () => {
		mocked.ask.mockResolvedValueOnce(signIn);
		await session.start();
	});

	it('comes when any call hears that the sign-in is over', () => {
		mocked.told?.('sign-in-needed');

		expect(session.state).toBe('signed-out');
		expect(session.user).toBeNull();
	});

	it('comes with the button', async () => {
		mocked.ask.mockResolvedValueOnce(undefined);
		await session.signOut();

		expect(mocked.ask).toHaveBeenLastCalledWith('logOut');
		expect(session.state).toBe('signed-out');
	});

	// Without an answer the cookie still works. Saying "signed out" would be a lie on a shared computer.
	it('does not come when the server did not hear it', async () => {
		mocked.ask.mockImplementationOnce(refuse('no-answer', 0));

		await expect(session.signOut()).rejects.toMatchObject({ kind: 'no-answer' });
		expect(session.state).toBe('signed-in');
	});
});
