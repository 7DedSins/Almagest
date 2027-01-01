import { expect, it } from 'vitest';
import { authorLetter, volumeTitle } from '../src/lib/books/names';

it.each([
	['Star 03 - The Wall', 'Star', 'The Wall'],
	['STAR: Volume 2.5 \u2014 Copper Moon', 'Star', 'Copper Moon'],
	['Star \u2013 03 \u2013 The Wall', 'Star', 'The Wall'],
	['Star 03', 'Star', 'Star 03'],
	['Starlight', 'Star', 'Starlight'],
	['[Star]+ 03 - <img src=x>', '[Star]+', '<img src=x>'],
	['Star 03 - !!!', 'Star', 'Star 03 - !!!'],
	['Anything', '', 'Anything'],
	['', 'Star', '']
])('finds the title in %j for series %j', (title, series, expected) => {
	expect(volumeTitle(title, series)).toBe(expected);
});

it.each([['Mira Vale', 'V'], ['Vale, Mira', 'V'], ['\u00c9lodie', '\u00c9'], ['', '#'], ['<b>', '#']])(
	'finds the author letter of %j', (name, letter) => expect(authorLetter(name)).toBe(letter)
);
