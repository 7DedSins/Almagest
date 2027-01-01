import type { Place } from '#lib/api/types.js';
import type { ReadingPlace } from './place.svelte.js';
import { View, type Location } from './foliate/view.js';
import type { EPUB, TocItem } from './foliate/epub.js';
import { ReaderFonts } from './fonts.js';
import type { Preferences } from './prefs.svelte.js';
import { bookStyles, pageColours } from './styles.js';

export type ContentsItem = { label: string; target: string | number | null; children: ContentsItem[] };
type CfiView = View & { resolveCFI(cfi: string): ReturnType<View['resolveNavigation']> };
type Target = string | number | { fraction: number };
type ReaderEvents = { outside: (address: string) => void; problem: (error: unknown) => void; end: () => void; showHeader: () => void; turn: (place: ReadingPlace, jump: boolean) => void };

export class EpubEngine {
	ready = $state(false);
	fraction = $state(0);
	chapter = $state('');
	chapterPage = $state(1);
	chapterPages = $state(1);
	pagesLeft = $state(0);
	atStart = $state(true);
	atEnd = $state(false);
	chapterStart = $state(true);
	chapterEnd = $state(false);
	toc = $state.raw<ContentsItem[]>([]);
	current = $state<string | number>(0);
	back = $state<number | null>(null);
	// A book with fixed pages is like a PDF: each page is a picture of its own, and letters cannot grow.
	fixed = $state(false);
	// True while a chapter is one long page.
	scrolls = $state(false);
	#index = 0;
	#earlier: string | undefined;
	#turns = 0;
	#view?: View;
	#book?: EPUB;
	#fonts = new ReaderFonts();
	#fontChange = 0;
	#held?: { index: number; range: Range | null | undefined };
	#busy = false;
	// Turns that were asked for while another one was still moving.
	#waiting: (() => Promise<unknown>)[] = [];
	#scroll = false;
	#lastWheel = -Infinity;
	#lastWheelTurn = -Infinity;
	#selecting = false;
	#selectionStart?: [number, number];
	#labels = new Map<number, string>();
	// The entries of the contents that begin in each file, in the order of the book. Many books have ten chapters in one file.
	#starts = new Map<number, TocItem[]>();
	#fractions: number[] = [];
	#targets = new Map<TocItem, string | number>();

	constructor(readonly element: HTMLElement, readonly area: HTMLElement, readonly signal: AbortSignal, readonly events: ReaderEvents) {}

	async open(book: EPUB, title: string, prefs: Preferences, place?: Place): Promise<void> {
		this.#book = book;
		const view = new View();
		this.#view = view;
		this.area.append(view);
		view.style.display = 'block';
		view.style.width = '100%';
		view.style.height = '100%';
		view.addEventListener('load', (event) => {
			const { doc, index } = (event as CustomEvent<{ doc: Document; index: number }>).detail;
			this.#index = index;
			this.#wire(doc, title);
		});
		view.addEventListener('relocate', (event) => this.#relocate((event as CustomEvent<Location>).detail));
		view.addEventListener('end', () => this.events.end());
		view.addEventListener('problem', (event) => {
			if (!this.signal.aborted) this.events.problem((event as CustomEvent).detail.error);
		});
		view.addEventListener('link', (event) => {
			event.preventDefault();
			const { href } = (event as CustomEvent<{ href: string }>).detail;
			void this.goTo(href);
		});
		view.addEventListener('external-link', (event) => {
			this.events.outside((event as CustomEvent<{ href_: string }>).detail.href_);
		});
		await view.open(book);
		this.fixed = view.isFixedLayout;

		if (this.signal.aborted) {
			view.close();
			this.signal.throwIfAborted();
		}

		view.renderer.addEventListener('relocate', (event) => {
			// A swipe snaps inside Foliate without going through the shell's turn controls.
			const reason = (event as CustomEvent<{ reason: string }>).detail.reason;
			if (reason !== 'snap' && reason !== 'scroll') return;
			this.#held = undefined;
			if (this.ready && !this.#busy) this.#turned();
		});
		const indexes = new Map(book.sections.map((section, index) => [section.id, index]));
		const convert = (item: TocItem): ContentsItem => {
			const target = item.href;
			if (target) {
				this.#targets.set(item, target);
				const index = indexes.get(target.split('#')[0]);
				if (index !== undefined) {
					if (!this.#labels.has(index)) this.#labels.set(index, item.label);
					this.#starts.set(index, [...(this.#starts.get(index) ?? []), item]);
				}
			}
			return { label: item.label, target, children: item.subitems?.map(convert) ?? [] };
		};
		this.toc = book.toc?.length ? book.toc.map(convert)
			: book.sections.map((_, index) => ({ label: 'Part ' + (index + 1), target: index, children: [] }));
		this.#fractions = view.getSectionFractions();
		await this.apply(prefs);
		this.signal.throwIfAborted();
		await this.#restore(view, place);
		this.signal.throwIfAborted();
		this.ready = view.renderer.getContents().length > 0;
	}

	async #restore(view: View, place?: Place): Promise<void> {
		const locator = place?.locator;
		if (!locator) {
			await view.init({ showTextStart: true });
			return;
		}

		const locations = locator.locations && typeof locator.locations === 'object' ? locator.locations : {};
		const fragments = 'fragments' in locations ? locations.fragments : undefined;
		const cfi = Array.isArray(fragments) ? fragments.find((value): value is string =>
			typeof value === 'string' && value.startsWith('epubcfi(') && value.endsWith(')')) : undefined;

		if (cfi) {
			let target: ReturnType<View['resolveNavigation']>;
			try {
				target = (view as CfiView).resolveCFI(cfi);
			} catch {
				// An old CFI can refer to a spine that has changed. Try the chapter file below.
			}

			if (target && Number.isInteger(target.index) && view.book.sections[target.index]) {
				const { index, anchor } = target;
				let resolved = true;

				try {
					await view.renderer.goTo({
						index,
						anchor: typeof anchor === 'function' ? (doc: Document) => {
							try {
								const range = anchor(doc);
								resolved = !!range;
								// The styles of the book come a moment later and move the words to another page. So the saved words themselves are kept,
								// and not the first words of the page on which they seem to stand now.
								if (range instanceof doc.defaultView!.Range) this.#held = { index, range };
								return range;
							} catch {
								resolved = false;
								return 0;
							}
						} : anchor
					});

					if (resolved) return;
				} catch {
					// A CFI can resolve to a range that the renderer cannot show. Try the chapter fraction.
					this.signal.throwIfAborted();
				}
			}
		}

		const href = locator.href;
		let chapter: ReturnType<View['resolveNavigation']>;

		if (typeof href === 'string') {
			try {
				const path = href.split('#')[0];
				const decoded = decodeURI(path);
				const sections = view.book.sections;
				const index = sections.findIndex((section) => section.id === path || section.id === decoded);

				if (index >= 0) {
					chapter = { index };
				} else {
					// "chapter3.xhtml" can name "OEBPS/chapter3.xhtml" when only one chapter ends that way.
					const matches = sections.filter((section) => section.id.endsWith('/' + decoded));
					if (matches.length === 1) chapter = { index: sections.indexOf(matches[0]) };
				}
			} catch {
				// Another program can send a file name with an invalid escape. Use the book fraction below.
			}
		}

		if (chapter && view.book.sections[chapter.index]) {
			const progression = 'progression' in locations ? locations.progression : undefined;
			const anchor = !this.fixed && typeof progression === 'number' && Number.isFinite(progression)
				? Math.max(0, Math.min(1, progression)) : 0;
			await view.renderer.goTo({ index: chapter.index, anchor });
		} else {
			await view.goToFraction(place.totalProgression);
		}
	}

	restore(place: Place): Promise<void> {
		return this.#move((view) => this.#restore(view, place));
	}

	place(): ReadingPlace | undefined {
		const location = this.#view?.lastLocation;
		const renderer = this.#view?.renderer;
		const href = this.#book?.sections[this.#index]?.id;
		if (!location || !renderer || !href) return;

		const progression = this.fixed ? 0 : this.scrolls
			? Math.min(1, Math.max(0, (renderer.start ?? 0) / (renderer.viewSize || 1)))
			: (this.chapterPage - 1) / Math.max(1, this.chapterPages - 1);
		const totalProgression = this.atEnd ? 1 : this.fraction;
		const locator = {
			href,
			type: 'application/xhtml+xml',
			title: this.chapter.slice(0, 256),
			locations: { progression, totalProgression, position: this.#index + 1, fragments: [location.cfi] },
			text: { highlight: Array.from(location.range?.toString().trim() ?? '').slice(0, 80).join('') }
		};
		const bytes = () => new TextEncoder().encode(JSON.stringify(locator)).length;

		// A long chapter name or CFI can take most of the 8 KB. Keep the chapter and its fraction first.
		if (bytes() > 8192) locator.title = '';
		if (bytes() > 8192) locator.text.highlight = '';
		if (bytes() > 8192) locator.locations.fragments = [];
		if (bytes() > 8192) return;

		return { locator, totalProgression };
	}

	close(): void {
		this.#fontChange++;
		this.#view?.close();
		this.#view?.remove();
		this.#book?.destroy();
		this.#fonts.close();
		this.#view = undefined;
		this.#book = undefined;
	}

	async apply(prefs: Preferences): Promise<void> {
		const view = this.#view;
		if (!view?.renderer) return;
		const stamp = ++this.#fontChange;
		const renderer = view.renderer;
		// The words that were in view before the first change. They are kept until somebody moves in the book. With a new choice after each step
		// of the slider, the page would go back a little every time.
		if (!this.#held?.range) this.#held = { index: this.#index, range: view.lastLocation?.range };
		const { index, range } = this.#held;
		const attributes = {
			flow: prefs.flow === 'scroll' ? 'scrolled' : 'paginated',
			margin: '12px',
			gap: [2, 4, 7, 11, 15][prefs.margins] + '%',
			'max-inline-size': (720 * prefs.size / 100) + 'px'
		};
		this.#scroll = prefs.flow === 'scroll' && !this.fixed;
		this.scrolls = this.#scroll;

		for (const [key, value] of Object.entries(attributes)) {
			if (renderer.getAttribute(key) !== value) renderer.setAttribute(key, value);
		}

		const fonts = await this.#fonts.load(prefs.font, this.signal).catch(() => []);
		if (this.signal.aborted || stamp !== this.#fontChange) return;
		renderer.setStyles?.(bookStyles(prefs, pageColours(this.element), fonts));

		await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
		if (this.signal.aborted || stamp !== this.#fontChange) return;

		if (range && index === this.#index) await renderer.goTo({ index, anchor: range });
	}

	#relocate(location: Location): void {
		const renderer = this.#view?.renderer;
		if (!renderer) return;
		this.#index = location.section?.current ?? this.#index;
		this.fraction = Number.isFinite(location.fraction) ? Math.min(1, Math.max(0, location.fraction)) : 0;
		this.current = (location.tocItem && this.#targets.get(location.tocItem)) ?? this.#index;
		this.chapter = location.tocItem?.label ?? this.#labels.get(this.#index) ?? 'Part ' + (this.#index + 1);
		const sections = this.#book?.sections ?? [];
		const last = sections.findLastIndex(({ linear }) => linear !== 'no');

		if (this.fixed) {
			this.chapterPages = sections.length;
			this.chapterPage = this.#index + 1;
			this.atStart = this.#index === 0;
			this.atEnd = this.#index >= last;
			return;
		}

		// The paginator adds one blank page at each end.
		this.chapterPages = Math.max(1, (renderer.pages ?? 3) - 2);
		this.chapterPage = Math.max(1, Math.min(this.chapterPages, renderer.page ?? 1));
		this.pagesLeft = Math.min(this.chapterPages - this.chapterPage, this.#pagesToNext(location.tocItem) ?? Infinity);
		this.chapterStart = this.#scroll ? (renderer.start ?? 0) < 2 : this.chapterPage === 1;
		this.chapterEnd = this.#scroll ? (renderer.viewSize ?? 0) - (renderer.end ?? 0) <= 2 : this.chapterPage >= this.chapterPages;
		this.atStart = this.#scroll ? this.#index === 0 && this.chapterStart : !!renderer.atStart;
		this.atEnd = this.#scroll ? this.#index >= last && this.chapterEnd : !!renderer.atEnd;
	}

	// pagesToNext is 3 when the next chapter of the same file begins three pages further. Without such a chapter it is undefined.
	#pagesToNext(item: TocItem | null | undefined): number | undefined {
		const starts = this.#starts.get(this.#index) ?? [];
		const next = starts[item ? starts.indexOf(item) + 1 : 0];
		const id = next?.href?.split('#')[1];
		const doc = this.#view?.renderer.getContents()[0]?.doc;
		const width = this.#view?.renderer.size;

		// In a book that runs from right to left or from top to bottom, the places are counted in another way.
		if (!id || !doc || !width || this.#view?.book.dir === 'rtl' || this.#view?.renderer.getAttribute('dir') === 'rtl') return;
		const box = doc.getElementById(id)?.getBoundingClientRect();

		if (!box || (!box.left && !box.top)) return;
		// Page 1 is from 0 to 800, page 2 from 800 to 1600. A heading at the top of a page means that the chapter ended on the page before.
		const page = Math.floor(box.left / width) + 1;
		const top = box.top < doc.documentElement.clientHeight * .15 && box.left % width < width / 3;
		return Math.max(0, page - this.chapterPage - (top ? 1 : 0));
	}

	// chapterAt gives "" when several chapters begin in the same file, because the page cannot know which one it is before it opens the file.
	chapterAt(fraction: number): string {
		if (Math.round(fraction * 100) === Math.round(this.fraction * 100)) return this.chapter;

		const next = this.#fractions.findIndex((start) => start > fraction + Number.EPSILON);
		const index = next < 0 ? Math.max(0, this.#fractions.length - 1) : Math.max(0, next - 1);
		if ((this.#starts.get(index)?.length ?? 0) > 1) return '';
		return this.#labels.get(index) ?? 'Part ' + (index + 1);
	}

	// how is "turn" for one page further and "jump" for another place. Without it, the place is not saved.
	async #move(action: (view: View) => Promise<unknown>, how?: 'turn' | 'jump'): Promise<void> {
		if (!this.#view || this.signal.aborted) return;

		// Somebody who presses the key three times quickly wants three pages. More than that is a key that is held down.
		if (this.#busy) {
			if (this.#waiting.length < 3) this.#waiting.push(() => this.#move(action, how));
			return;
		}

		this.#busy = true;
		this.#held = undefined;
		const before = this.#view.lastLocation;

		try {
			await action(this.#view);
			const after = this.#view?.lastLocation;

			if (how && after && !this.signal.aborted &&
				(before?.cfi !== after.cfi || before?.fraction !== after.fraction)) {
				this.#turned(how === 'jump');
			}
		} catch (error) {
			if (!this.signal.aborted) this.events.problem(error);
			this.#waiting = [];
		} finally {
			this.#busy = false;
		}

		void this.#waiting.shift()?.();
	}

	#turned(jump = false): void {
		const place = this.place();
		if (place) this.events.turn(place, jump);
		if (!jump && this.back !== null && ++this.#turns >= 10) this.dismissBack();
	}

	next(): Promise<void> {
		if (this.#scroll && this.atEnd) {
			this.events.end();
			return Promise.resolve();
		}
		return this.#move((view) => view.next(), 'turn');
	}

	previous(): Promise<void> {
		return this.#move((view) => view.prev(), 'turn');
	}

	left(): Promise<void> {
		return this.#move((view) => view.goLeft(), 'turn');
	}

	right(): Promise<void> {
		return this.#move((view) => view.goRight(), 'turn');
	}

	async goTo(target: Target): Promise<void> {
		await this.#move(async (view) => {
			const resolved = view.resolveNavigation(target);
			if (!resolved || !Number.isInteger(resolved.index) || resolved.index < 0 || resolved.index >= view.book.sections.length) return;
			this.#earlier = view.lastLocation?.cfi;
			this.back = this.fraction;
			this.#turns = 0;
			await view.renderer.goTo(resolved);
		}, 'jump');
	}

	dismissBack(): void {
		this.back = null;
		this.#earlier = undefined;
	}

	async goBack(): Promise<void> {
		const earlier = this.#earlier;
		this.dismissBack();
		if (earlier) await this.#move((view) => view.goTo(earlier), 'jump');
	}

	key(event: KeyboardEvent): void {
		if (event.defaultPrevented || event.ctrlKey || event.altKey || event.metaKey ||
			(event.target as Element | null)?.closest?.('input, select, textarea, dialog')) return;

		switch (event.key) {
			case 'Escape': this.events.showHeader(); return;
			case 'ArrowLeft': if (this.#scroll) return; void this.left(); break;
			case 'ArrowRight': if (this.#scroll) return; void this.right(); break;
			case 'ArrowUp': if (!this.#scroll) return; void this.previous(); break;
			case 'ArrowDown': if (!this.#scroll) return; void this.next(); break;
			case 'PageUp': void this.previous(); break;
			case 'PageDown': void this.next(); break;
			case ' ':
				// On a button, Space presses it. The arrows still turn the page there, for example after the sheet "Aa" was closed.
				if ((event.target as Element | null)?.closest?.('a, button, [role="link"]')) return;
				if (event.shiftKey) void this.previous();
				else void this.next();
				break;
			case 'Home':
			case 'End':
				void this.#move((view) => view.renderer.goTo({ index: this.#index, anchor: event.key === 'Home' ? 0 : 1 }), 'jump');
				break;
			default: return;
		}

		event.preventDefault();
	}

	#wire(doc: Document, title: string): void {
		const frame = doc.defaultView?.frameElement;
		if (!frame) return;
		frame.setAttribute('title', title);
		doc.addEventListener('keydown', (event) => {
			if (event.ctrlKey || event.altKey || event.metaKey) return;
			const outside = (event.target as Element | null)?.closest?.('[data-outside]');
			if (outside && event.key === 'Enter') {
				event.preventDefault();
				this.events.outside(outside.getAttribute('data-outside')!);
				return;
			}
			this.key(event);
		});
		doc.addEventListener('pointerdown', (event) => {
			this.#selecting = !!doc.getSelection() && !doc.getSelection()!.isCollapsed;
			this.#selectionStart = [event.clientX, event.clientY];
		});
		doc.addEventListener('click', (event) => {
			// Foliate handles links during bubbling. A selection click must reach neither that handler nor the page turn.
			if (this.#selecting || doc.getSelection()?.isCollapsed === false ||
				(this.#selectionStart && Math.hypot(event.clientX - this.#selectionStart[0], event.clientY - this.#selectionStart[1]) > 8)) {
				event.preventDefault();
				event.stopImmediatePropagation();
			}
		}, true);
		doc.addEventListener('click', (event) => {
			const link = (event.target as Element | null)?.closest?.('a, [data-outside]');
			const outside = link?.getAttribute('data-outside');
			if (outside) this.events.outside(outside);
			if (this.#scroll) this.events.showHeader();
			if (this.#scroll || link) return;
			const area = this.area.getBoundingClientRect();
			const box = frame.getBoundingClientRect();
			// A fixed page of 600 pixels can be drawn 300 wide. The place of the click is told in its own 600.
			const scale = box.width / ((frame as HTMLElement).offsetWidth || box.width);
			const position = (box.left + event.clientX * scale - area.left) / area.width;
			if (position < 0.3) void this.left();
			else if (position > 0.7) void this.right();
			else this.events.showHeader();
		});
		doc.addEventListener('wheel', (event) => {
			if (this.#scroll || event.ctrlKey || event.altKey || event.metaKey || !event.deltaY) return;
			event.preventDefault();
			const now = performance.now();
			const fresh = now - this.#lastWheel > 160 || event.deltaMode !== 0;
			this.#lastWheel = now;
			if (!fresh || now - this.#lastWheelTurn < 250) return;
			this.#lastWheelTurn = now;
			if (event.deltaY > 0) void this.next();
			else void this.previous();
		}, { passive: false });
	}
}
