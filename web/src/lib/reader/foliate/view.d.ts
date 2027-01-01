import type { EPUB, TocItem } from './epub.js';

export type Location = {
	// 0.41 after 41 percent of the book.
	fraction: number;
	section: { current: number; total: number };
	tocItem: TocItem | null | undefined;
	// "epubcfi(/6/4!/4/2,/1:0,/1:50)", the exact words on the page.
	cfi: string;
	range: Range | null;
};

// The elements <foliate-paginator> and <foliate-fxl>. flow, margin, gap, max-inline-size and animated are attributes.
export type Renderer = HTMLElement & {
	setStyles?: (styles: string | [string, string]) => void;
	getContents: () => { doc: Document; index?: number }[];
	goTo: (target: { index: number; anchor?: unknown }) => Promise<void>;
	readonly scrolled?: boolean;
	readonly start?: number;
	readonly end?: number;
	readonly viewSize?: number;
	readonly page?: number;
	readonly pages?: number;
	// The width of one page, or its height when the lines run from top to bottom.
	readonly size?: number;
	readonly atStart?: boolean;
	readonly atEnd?: boolean;
};

// The element <foliate-view>. It sends the events load, relocate, link, external-link, problem and end.
export class View extends HTMLElement {
	book: EPUB;
	renderer: Renderer;
	isFixedLayout: boolean;
	lastLocation: Location | null | undefined;
	open(book: EPUB): Promise<void>;
	close(): void;
	init(options: { lastLocation?: string; showTextStart?: boolean }): Promise<void>;
	resolveNavigation(target: unknown): { index: number; anchor?: unknown } | null | undefined;
	goTo(target: string | number | { fraction: number }): Promise<{ index: number } | undefined>;
	goToFraction(fraction: number): Promise<void>;
	prev(distance?: number): Promise<void>;
	next(distance?: number): Promise<void>;
	goLeft(): Promise<void>;
	goRight(): Promise<void>;
	getSectionFractions(): number[];
}
