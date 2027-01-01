// "ht\u0009tps:" is "https:" to a browser. Judge the same address the browser will use.
export function addressText(text: string): string {
	return text.replace(/[\u0000-\u001f\u007f]/g, '').trim();
}

export function relativeAddress(text: string): boolean {
	// "/api/v1/home" is on the server. Book parts are relative to another part.
	return !!text && !/^(?:[a-z][a-z\d+.-]*:|\/|\\)/i.test(text) && !text.includes('\\');
}

const allowed = (url: string) => relativeAddress(url) ||
	/^data:(?:image\/|font\/|application\/(?:x-)?font)/i.test(url);

// "\69mport" is "import" to a browser. Only letters and the signs of an address are turned back, because only they can hide something.
// "\201c" stays as it is: it is the quotation mark of many books, and "\31" stays too, because a name may not begin with a digit.
function unescapeCss(text: string): string {
	return text.replace(/\\(?:([\da-f]{1,6})(?:\r\n|[ \t\r\n\f])?|([\s\S]))/gi, (whole, hex: string | undefined, char: string) => {
		const sign = hex ? String.fromCodePoint(Math.min(parseInt(hex, 16), 0xffff)) : char;
		return /^[a-z:/@]$/i.test(sign) ? sign : whole;
	});
}

function cleanImages(text: string): string {
	// A quoted argument of image-set can be a picture address even without url().
	const sets = /(?:-webkit-)?image-set\(/gi;
	let result = '';
	let start = 0;

	for (let match = sets.exec(text); match; match = sets.exec(text)) {
		let depth = 1;
		let quote = '';
		let end = sets.lastIndex;
		let safe = true;
		let value = '';

		for (; end < text.length && depth; end++) {
			const char = text[end];

			if (quote) {
				if (char === quote) {
					safe = safe && allowed(addressText(value));
					quote = '';
				} else {
					value += char;
				}
			} else if (char === '"' || char === "'") {
				quote = char;
				value = '';
			} else if (char === '(') {
				depth++;
			} else if (char === ')') {
				depth--;
			}
		}

		result += text.slice(start, match.index) + (safe && !depth ? text.slice(match.index, end) : 'none');
		start = end;
		sets.lastIndex = end;
	}

	return result + text.slice(start);
}

export function cleanCss(text: string): string {
	const decoded = unescapeCss(text).replace(/\/\*[\s\S]*?(?:\*\/|$)/g, '');
	return cleanImages(decoded)
		// The parts loader has decoded the sheet. The Blob is now UTF-8.
		.replace(/^\s*@charset\s+(?:"[^"]*"|'[^']*')\s*;/i, '')
		.replace(/@import\b(?:[^;{}"']|"[^"]*"|'[^']*')*(?:;|(?=[{}])|$)/gi, (rule) => {
			const url = /^@import\s+(?:url\(\s*)?(?:"([^"]*)"|'([^']*)'|([^\s'";()]+))/i.exec(rule);
			return url && relativeAddress(addressText(url[1] ?? url[2] ?? url[3])) ? rule : '';
		})
		// "image(...)" and "src(...)" also allow addresses without url().
		.replace(/(?:^|[^\w-])(?:-webkit-)?(?:image|src|expression|attr)\([^;{}]*?(?=;|}|$)/gi, ' none')
		.replace(/@namespace\b[^;{}]*;|\burl\(\s*(?:"([^"]*)"|'([^']*)'|([^"'()]*?))\s*\)/gi, (whole, double, single, bare) =>
			whole.startsWith('@') || allowed(addressText(double ?? single ?? bare)) ? whole : 'none')
		// Newer browsers read url("address" words) too. What the line above did not understand becomes a place in this page, so nothing is loaded.
		.replace(/\burl\(\s*(["']?)\s*(?!data:(?:image\/|font\/|application\/(?:x-)?font))(?=[a-z][a-z\d+.-]*:|\/|\\)/gi, 'url($1#')
		.replace(/(?:-moz-binding|behavior)\s*:[^;{}]*/gi, '')
		.replace(/(\b(?:font-size|line-height)\s*:\s*)([+-]?(?:\d*\.)?\d+)(px|pt)\b/gi,
			(_, property, size, unit) => property + Number(size) / (unit.toLowerCase() === 'px' ? 16 : 12) + 'rem')
		.replace(/(\bposition\s*:\s*)fixed\b/gi, '$1absolute');
}
