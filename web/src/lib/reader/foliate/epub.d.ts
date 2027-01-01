export type TocItem = { label: string; href: string | null; subitems?: TocItem[] | null; id?: number };

export type Section = {
	id: string;
	load: () => Promise<string | null>;
	unload: () => void;
	size: number;
	linear: string | null;
};

type ManifestItem = { href: string; id?: string; mediaType: string };

// Only what our own code uses. The constructor gets the parts of the ZIP file from us.
export class EPUB {
	constructor(options: {
		loadText: (name: string) => Promise<string | null>;
		loadBlob: (name: string, type?: string) => Promise<Blob | null>;
		getSize: (name: string) => number;
		sha1: (text: string) => Promise<Uint8Array>;
		unlisted: (name: string) => ManifestItem | undefined;
		clean: (doc: Document) => void;
	});
	init(): Promise<this>;
	sections: Section[];
	toc: TocItem[] | null;
	dir: string | null;
	metadata: { title?: unknown; language?: string | string[] };
	rendition: { layout?: string; spread?: string };
	resources: { manifest: ManifestItem[]; spine: { idref: string }[]; getItemByID(id: string): ManifestItem | undefined };
	destroy(): void;
}
