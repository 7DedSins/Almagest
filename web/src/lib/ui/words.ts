const numbers = new Intl.NumberFormat('en-GB');
const dates = new Intl.DateTimeFormat('en-GB', { dateStyle: 'long', timeStyle: 'short' });
const days = new Intl.DateTimeFormat('en-GB', { dateStyle: 'long' });
// A date that is printed in a book is the same everywhere. In the time zone of the person, 1 May could become 30 April.
const printedDays = new Intl.DateTimeFormat('en-GB', { dateStyle: 'long', timeZone: 'UTC' });
const printedMonths = new Intl.DateTimeFormat('en-GB', { month: 'long', year: 'numeric', timeZone: 'UTC' });
const sizes = new Intl.NumberFormat('en-GB', { maximumFractionDigits: 1 });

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

// date gives "28 December 2026" for a moment such as "2026-12-28T10:00:00Z".
export function date(text: string): string {
	return days.format(new Date(text));
}

// published is for the date inside a book. "2019-05-01" gives "1 May 2019" and "2019-05" gives "May 2019".
// "2019", and everything that is no date, such as "in the spring", stays as it is.
export function published(text: string): string {
	const [, month, day] = text.match(/^\d{4}-(\d{2})(-\d{2})?$/) ?? [];
	const time = new Date(text);

	if (!month || Number.isNaN(time.getTime())) {
		return text;
	}

	return (day ? printedDays : printedMonths).format(time);
}

// language('en') gives "English". A code that nobody knows stays as it is.
export function language(code: string): string {
	try {
		// Without "none", the browser would make "xx (KLINGON)" from a code that it does not know.
		return new Intl.DisplayNames('en', { type: 'language', fallback: 'none' }).of(code) ?? code;
	} catch {
		// "in English" is no code at all, and then the browser throws.
		return code;
	}
}

// size(1_572_864) gives "1.5 MB", and size(4_294_967_296) gives "4 GB".
export function size(bytes: number): string {
	const mega = bytes / 1024 / 1024;
	const [value, unit] = mega < 1 ? [bytes / 1024, 'KB'] : mega < 1024 ? [mega, 'MB'] : [mega / 1024, 'GB'];

	return `${sizes.format(value)} ${unit}`;
}

// role('translator') gives "Translator".
export function role(name: string): string {
	return name.charAt(0).toUpperCase() + name.slice(1);
}
