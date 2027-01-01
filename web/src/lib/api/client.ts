import { addresses, type Operations, type Problem as ApiProblem } from './types';

// 'urn:almagest:problem:setup-not-near' gives 'setup-not-near'.
type ShortName<Type> = Type extends `urn:almagest:problem:${infer Name}` ? Name : never;

// 'no-answer' is our own: the server cannot be reached, or something else answered in its place.
export type ProblemKind = ShortName<ApiProblem['type']> | 'no-answer';

// Problem is the one kind of mistake that ask throws. Compare kind and never detail, because the texts can change.
export class Problem extends Error {
	constructor(
		// Not ProblemKind: a newer server can send a kind that this page does not know.
		readonly kind: string,
		// For example 403, or 0 when there was no answer at all.
		readonly status: number,
		readonly detail: string,
		// Seconds to wait after too many wrong passwords, for example 840.
		readonly retryAfter: number | null = null
	) {
		super(detail || kind);
		this.name = 'Problem';
	}
}

type SignInNeeded = 'sign-in-needed' | 'setup-needed';
let signInNeeded: ((kind: SignInNeeded) => void) | undefined;

// The session listens here. So every call in every page notices when a sign-in is over.
export function onSignInNeeded(listener: (kind: SignInNeeded) => void): void {
	signInNeeded = listener;
}

// For getBook this is { path: { id: string } }, and for getHome it is {}.
type RequestFor<Name extends keyof Operations> = Omit<Operations[Name], 'answer'>;

// A call that needs an id or a body must have one. For the others, the request can be left out.
type RequestArgs<Name extends keyof Operations> =
	Extract<Operations[Name], { path: unknown } | { body: unknown }> extends never
		? [request?: keyof RequestFor<Name> extends never ? Record<string, never> : RequestFor<Name>, signal?: AbortSignal]
		: [request: RequestFor<Name>, signal?: AbortSignal];

type RequestParts = {
	path?: { id: string };
	query?: Record<string, string | number | undefined>;
	body?: unknown;
};

export function readProblem(response: Response, data: unknown): Problem {
	const prefix = 'urn:almagest:problem:';

	if (typeof data !== 'object' || data === null || !('type' in data) ||
		typeof data.type !== 'string' || !data.type.startsWith(prefix) || data.type === prefix) {
		return new Problem('no-answer', response.status, '');
	}

	const detail = 'detail' in data && typeof data.detail === 'string' ? data.detail : '';
	const header = response.headers.get('Retry-After');
	// Retry-After can also be a date. The page only uses a count of seconds.
	const seconds = header !== null && /^\d+$/.test(header) ? Number(header) : NaN;

	return new Problem(data.type.slice(prefix.length), response.status, detail, Number.isSafeInteger(seconds) ? seconds : null);
}

// ask('getBook', { path: { id } }) sends GET /api/v1/books/... and gives the book. TypeScript knows from the name what goes in and what comes out.
export function ask<Name extends keyof Operations>(
	name: Name,
	...args: RequestArgs<NoInfer<Name>>
): Promise<Operations[Name]['answer']>;
export async function ask(name: keyof Operations, request?: RequestParts, signal?: AbortSignal): Promise<unknown> {
	// 'GET /api/v1/books/{id}' gives 'GET' and '/api/v1/books/{id}'.
	const [method, path] = addresses[name].split(' ');
	let address = request?.path ? path.replace('{id}', encodeURIComponent(request.path.id)) : path;
	const query = new URLSearchParams();

	for (const [key, value] of Object.entries(request?.query ?? {})) {
		if (value !== undefined) {
			query.set(key, String(value));
		}
	}

	if (query.size > 0) {
		address += '?' + query.toString();
	}

	const headers = new Headers();

	// Another website cannot send this header, so the server knows that the change comes from this page.
	if (method !== 'GET') {
		headers.set('X-Almagest-CSRF', '1');
	}

	// Without a body, stringify gives undefined and not a text.
	const body = JSON.stringify(request?.body);

	if (body !== undefined) {
		headers.set('Content-Type', 'application/json');
	}

	let response: Response | undefined;
	let problem: Problem;

	try {
		// A reading place can finish saving after the page is closed.
		response = await fetch(address, { method, headers, body, signal, credentials: 'same-origin', cache: 'no-store', keepalive: name === 'saveProgress' });

		if (response.status === 204) {
			return undefined;
		}

		const contentType = response.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase();

		if (response.ok) {
			const content = await response.text();

			if (content === '') {
				return undefined;
			}

			if (contentType === 'application/json') {
				return JSON.parse(content);
			}
		}

		if (!response.ok && contentType === 'application/problem+json') {
			problem = readProblem(response, await response.json());
		} else {
			problem = new Problem('no-answer', response.status, '');
		}
	} catch (error) {
		// The page itself cancelled the call, for example because somebody typed the next letter of a search.
		if (error instanceof DOMException && error.name === 'AbortError') {
			throw error;
		}

		// fetch throws when there is no connection, and JSON.parse when the answer ends too early.
		problem = new Problem('no-answer', response?.status ?? 0, '');
	}

	noticeSignIn(problem);
	throw problem;
}

export function noticeSignIn(problem: Problem): void {
	if (problem.status === 401 && (problem.kind === 'sign-in-needed' || problem.kind === 'setup-needed')) {
		signInNeeded?.(problem.kind);
	}

}
