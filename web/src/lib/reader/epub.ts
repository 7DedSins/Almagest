import { Problem } from '#lib/api/client.js';
import { EPUB, type TocItem } from './foliate/epub.js';
import { clean } from './clean.js';
import { cleanCss } from './css.js';
import type { Parts } from './parts.js';
import { sha1 } from './sha1.js';

const xhtml = 'application/xhtml+xml';
const svg = 'image/svg+xml';
const css = 'text/css';
const namespace = 'http://www.w3.org/1999/xhtml';
const types: Record<string, string> = {
	css, svg, png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg',
	gif: 'image/gif', webp: 'image/webp', avif: 'image/avif', bmp: 'image/bmp',
	woff: 'font/woff', woff2: 'font/woff2', otf: 'font/otf', ttf: 'font/ttf'
};

function page(): XMLDocument {
	const doc = document.implementation.createDocument(namespace, 'html');
	doc.documentElement.append(doc.createElementNS(namespace, 'head'), doc.createElementNS(namespace, 'body'));
	return doc;
}

function missingPage(): string {
	const doc = page();
	doc.documentElement.lastElementChild!.textContent = 'This part is missing in the file of the book.';
	return new XMLSerializer().serializeToString(doc);
}

function titleContents(items: TocItem[]): void {
	for (const item of items) {
		if (!item.label?.trim()) item.label = 'Without a title';
		if (item.subitems) titleContents(item.subitems);
	}
}

export async function openEpub(parts: Parts): Promise<EPUB> {
	const chapters = new Map<string, string>();
	const sheets = new Set<string>();
	const synthetic = new Set<string>();
	const epub = new EPUB({
		async loadText(name) {
			const type = chapters.get(name);
			const stylesheet = !type && (/\.css$/i.test(name) || sheets.has(name));
			let text = await parts.text(name, stylesheet);

			if (stylesheet) return text === null ? null : cleanCss(text);
			// The line <?xml encoding="windows-1252"?> was true for the file. The text goes on as UTF-8, and with the old line an "\u00e9" would be read as two letters.
			text = text?.replace(/^\s*<\?xml\b[^>]*\?>/i, '') ?? null;
			if (!type) return text;
			if (!text) return missingPage();
			// clean.ts drops <base> too. The browser already complains about it while the text is read, and that would hide real complaints.
			text = text.replace(/<\/?base\b[^>]*>/gi, '');
			if (type === svg) {
				const parsed = new DOMParser().parseFromString(text, svg);
				if (parsed.documentElement.namespaceURI === 'http://www.w3.org/2000/svg') {
					const doc = page();
					// "0 0 600 800" gives the size of the page to books with fixed pages.
					const [, , width, height] = parsed.documentElement.getAttribute('viewBox')?.trim().split(/[\s,]+/) ?? [];

					if (Number(width) > 0 && Number(height) > 0) {
						const meta = doc.createElementNS(namespace, 'meta');
						meta.setAttribute('name', 'viewport');
						meta.setAttribute('content', `width=${width}, height=${height}`);
						doc.documentElement.firstElementChild!.append(meta);
					}

					doc.documentElement.lastElementChild!.append(parsed.documentElement);
					return new XMLSerializer().serializeToString(doc);
				}
			}
			return text;
		},
		loadBlob: (name, type) => parts.blob(name, type),
		getSize: (name) => Math.max(1, parts.size(name)),
		sha1,
		clean,
		unlisted(name) {
			const mediaType = types[name.split('.').at(-1)?.toLowerCase() ?? ''];
			if (mediaType && parts.has(name)) return { href: name, mediaType };
		}
	});

	try {
		await epub.init();

		if (!epub.sections.some((section) => section.linear !== 'no')) throw new Problem('book-broken', 422, '');

		for (const item of epub.resources.manifest) {
			if (item.mediaType === css) sheets.add(item.href);
			if (item.mediaType === 'text/html' || item.mediaType === xhtml) {
				item.mediaType = xhtml;
				chapters.set(item.href, xhtml);
			}
		}

		const items = new Map(epub.resources.manifest.map((item) => [item.href, item]));
		for (const section of epub.sections) {
			const item = items.get(section.id);
			if (!item) continue;

			const type = item.mediaType;
			if (/^image\/(?:png|jpeg|gif|webp|avif|bmp|tiff)$/i.test(type)) {
				let url: string | undefined;
				let picture: string | undefined;

				section.load = async () => {
					if (url) return url;
					const doc = page();
					const body = doc.documentElement.lastElementChild!;
					const blob = await parts.blob(item.href, type);

					if (blob) {
						const image = doc.createElementNS(namespace, 'img');
						parts.signal.throwIfAborted();
						picture = URL.createObjectURL(blob);
						synthetic.add(picture);
						image.setAttribute('src', picture);
						image.setAttribute('alt', '');
						body.append(image);
					} else {
						body.textContent = 'This part is missing in the file of the book.';
					}

					parts.signal.throwIfAborted();
					url = URL.createObjectURL(new Blob([new XMLSerializer().serializeToString(doc)], { type: xhtml }));
					synthetic.add(url);
					return url;
				};

				const unload = section.unload;
				section.unload = () => {
					if (url) {
						URL.revokeObjectURL(url);
						synthetic.delete(url);
						url = undefined;
					}
					if (picture) {
						URL.revokeObjectURL(picture);
						synthetic.delete(picture);
						picture = undefined;
					}
					unload();
				};
			} else {
				item.mediaType = xhtml;
				chapters.set(item.href, type === svg ? svg : xhtml);
			}
		}

		if (epub.toc) titleContents(epub.toc);
		const destroy = epub.destroy.bind(epub);
		epub.destroy = () => {
			destroy();
			for (const url of synthetic) URL.revokeObjectURL(url);
			synthetic.clear();
		};

		return epub;
	} catch (error) {
		epub.destroy();
		if (error instanceof Problem || parts.signal.aborted) throw error;
		throw new Problem('book-broken', 422, '');
	}
}
