import { expect, it } from 'vitest';
import reference from '../../server/internal/api/openapi.yaml?raw';
import { Problem } from '../src/lib/api/client';
import { explain } from '../src/lib/api/explain';

// All short names in the reference, for example "wrong-code".
const kinds = [...reference.matchAll(/- urn:almagest:problem:([\w-]+)/g)].map(([, kind]) => kind);

it('has a sentence for every problem of the server', () => {
	expect(kinds.length).toBeGreaterThan(30);

	for (const kind of [...kinds, 'no-answer']) {
		const text = explain(new Problem(kind, 400, 'DETAIL OF THE SERVER'));

		expect(text, kind).toMatch(/^[A-Z][^]*[.]$/);
		expect(text, kind).not.toContain('DETAIL OF THE SERVER');
		expect(text, kind).not.toContain('undefined');
	}
});

// A later server can have a type that this page does not know. Its own text is better than nothing.
it('uses the text of the server for a problem that it does not know', () => {
	expect(explain(new Problem('brand-new', 409, 'The moon is full.'))).toBe('The moon is full.');
	expect(explain(new Problem('brand-new', 409, ''))).toMatch(/^[A-Z].*[.]$/);
});

it('does not know what happened with other mistakes', () => {
	expect(explain(new TypeError('x is not a function'))).toBe(explain(new Problem('brand-new', 0, '')));
});

it.each([
	[840, '14 minutes'],
	[841, '15 minutes'],
	[60, '1 minute'],
	[5, '1 minute'],
	[null, 'a few minutes']
])('says how long to wait: %s seconds are "%s"', (seconds, words) => {
	const text = explain(new Problem('too-many-tries', 429, '', seconds));

	expect(text).toContain(words);
	expect(text).not.toContain('1 minutes');
});
