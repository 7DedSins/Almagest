import { afterEach, expect, it, vi } from 'vitest';
import { Parts } from '../src/lib/reader/parts';

const bytes = (value: BodyInit) => new Response(value, { headers: { 'Content-Type': 'application/octet-stream' } });
const problem = (kind: string, status: number) => new Response(JSON.stringify({ type: 'urn:almagest:problem:' + kind }), {
	status, headers: { 'Content-Type': 'application/problem+json' }
});
const index = (...names: string[]) => Response.json({ version: 'a'.repeat(32), parts: names.map((name) => ({ name, size: 1 })) });

afterEach(() => vi.unstubAllGlobals());

it('finds last exact names, NFC names and unique case-insensitive names', async () => {
	vi.stubGlobal('fetch', vi.fn(async (url: string) => url.endsWith('/parts')
		? index('same', 'cafe\u0301', 'same', 'Picture', 'Contested', 'CONTESTED')
		: bytes(url.split('/').at(-1)!)));
	const parts = await Parts.open('file', new AbortController().signal);

	expect(await parts.text('same')).toBe('2');
	expect(await parts.text('caf\u00e9')).toBe('1');
	expect(await parts.text('picture')).toBe('3');
	expect(await parts.text('contested')).toBeNull();
	expect(await parts.blob('absent')).toBeNull();
});

it('uses the BOM first, with XML and CSS declarations as fallbacks', async () => {
	const encoder = new TextEncoder();
	const make = (prefix: string, value: number) => Uint8Array.from([...encoder.encode(prefix), value]);
	vi.stubGlobal('fetch', vi.fn(async (url: string) => {
		if (url.endsWith('/parts')) return index('book.xml', 'book.css', 'bom.xml');
		if (url.endsWith('/0')) return bytes(make(' \n<?xml version="1.0" encoding="windows-1252"?>', 0xe9));
		if (url.endsWith('/1')) return bytes(make('@charset "windows-1252";', 0x80));
		return bytes(Uint8Array.from([0xef, 0xbb, 0xbf, ...encoder.encode(' <?xml encoding="windows-1252"?>\u00e9')]));
	}));
	const parts = await Parts.open('file', new AbortController().signal);

	expect(await parts.text('book.xml')).toBe('<?xml version="1.0" encoding="windows-1252"?>\u00e9');
	expect(await parts.text('book.css')).toBe('@charset "windows-1252";\u20ac');
	expect(await parts.text('bom.xml')).toBe('<?xml encoding="windows-1252"?>\u00e9');
});

it('shares simultaneous reads and copy recovery, then retries the part', async () => {
	let first = true;
	const fetcher = vi.fn(async (url: string, options: RequestInit) => {
		if (url.endsWith('/parts')) return index('a', 'b');
		if (url.endsWith('/copy')) {
			expect(options.method).toBe('POST');
			first = false;
			return Response.json({ state: 'READY', copied: 0, reason: null });
		}
		return first ? problem('copy-needed', 409) : bytes('restored');
	});
	vi.stubGlobal('fetch', fetcher);
	const parts = await Parts.open('file', new AbortController().signal);
	const [a, blob, b] = await Promise.all([parts.text('a'), parts.blob('a'), parts.text('b')]);
	expect([a, await blob?.text(), b]).toEqual(['restored', 'restored', 'restored']);
	expect(fetcher.mock.calls.filter(([url]) => url.endsWith('/copy'))).toHaveLength(1);
	expect(fetcher.mock.calls.filter(([url]) => url.endsWith('/0'))).toHaveLength(2);
});

it('omits damaged assets and makes at most six simultaneous requests', async () => {
	const replies: ((response: Response) => void)[] = [];
	vi.stubGlobal('fetch', vi.fn(async (url: string) => url.endsWith('/parts')
		? index('0.css', '1', '2', '3', '4', '5', '6')
		: new Promise<Response>((resolve) => replies.push(resolve))));
	const parts = await Parts.open('file', new AbortController().signal);
	const calls = [parts.text('0.css'), ...Array.from({ length: 6 }, (_, i) => parts.blob(String(i + 1)))];
	await vi.waitFor(() => expect(replies).toHaveLength(6));
	replies[0](problem('book-too-large', 422));
	await vi.waitFor(() => expect(replies).toHaveLength(7));
	replies.slice(1).forEach((resolve) => resolve(bytes('picture')));
	expect((await Promise.all(calls))[0]).toBeNull();
});
