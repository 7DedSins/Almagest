// "Star 03 - The Wall" becomes "The Wall". Match a whole prefix and keep the original
// when what follows is only a number or punctuation. Names are plain text, even when they contain markup.
export function volumeTitle(title: string, series: string): string {
	const prefix = series.trim();
	const text = title.trim();

	if (!prefix || text.slice(0, prefix.length).toLowerCase() !== prefix.toLowerCase()) return title;

	const tail = text.slice(prefix.length);

	if (!/^[\s:\u2013\u2014-]/u.test(tail)) return title;

	const rest = tail.replace(/^[\s:\u2013\u2014-]+/u, '')
		.replace(/^(?:(?:book|vol\.?|volume|v)\s*)?\d+(?:\.\d+)?(?=$|[\s:\u2013\u2014-])/iu, '')
		.replace(/^[\s:\u2013\u2014-]+/u, '');

	return /\p{L}/u.test(rest) ? rest : title;
}

// "Mira Vale" and "Vale, Mira" both go under V.
export function authorLetter(name: string): string {
	const [family, given] = name.split(',', 2);
	const part = given === undefined ? family.trim().split(/\s+/u).at(-1) ?? '' : family.trim();
	return part.match(/^\p{L}/u)?.[0].toUpperCase() ?? '#';
}
