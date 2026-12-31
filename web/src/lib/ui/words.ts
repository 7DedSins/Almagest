const numbers = new Intl.NumberFormat('en-GB');
const dates = new Intl.DateTimeFormat('en-GB', { dateStyle: 'long', timeStyle: 'short' });

// count(1412, 'book') gives "1,412 books", and count(1412) gives "1,412".
export function count(number: number, word = '', plural = word + 's'): string {
	const value = numbers.format(number);

	return word ? value + ' ' + (number === 1 ? word : plural) : value;
}

// dateTime('2026-12-29T21:40:00Z') gives "29 December 2026 at 21:40" in the time zone of the person.
export function dateTime(text: string): string {
	// Some browsers write a comma between date and time, and some write "at".
	return dates.format(new Date(text)).replace(', ', ' at ');
}
