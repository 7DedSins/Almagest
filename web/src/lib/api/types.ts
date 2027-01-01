// Made from server/internal/api/openapi.yaml by TestWebTypes in server/tests. Do not change it by hand.

export type Account = {
	blocked: boolean;
	createdAt: string;
	id: string;
	role: 'owner' | 'reader';
	username: string;
};

export type ActiveScan = {
	done: number;
	folderId: string;
	libraryId: string;
	phase: 'LISTING' | 'COMPARING' | 'OPENING';
	startedAt: string;
	stopping: boolean;
	total: number;
};

export type Backups = {
	daily: boolean;
	items: Array<{
		bytes: number;
		createdAt: string;
	}>;
	keep: number;
};

export type Book = {
	addedAt: string;
	authors: Array<Named>;
	cover: Cover | null;
	description: string;
	editions: Array<Edition>;
	formats: Array<string>;
	id: string;
	identifiers: Record<string, string>;
	language: string;
	libraryId: string;
	missing: boolean;
	people: Array<Credit>;
	published: string;
	publisher: string;
	series: Array<Series>;
	seriesByHand: boolean;
	sources: Array<Source>;
	subjects: Array<string>;
	subtitle: string;
	title: string;
};

export type BookPage = {
	items: Array<BookSummary>;
	next: string | null;
	sources: Array<Source>;
};

export type BookPart = {
	name: string;
	size: number;
};

export type BookParts = {
	parts: Array<BookPart>;
	version: string;
};

export type BookState = {
	favorite: boolean;
	finishedAt: string | null;
	startedAt: string | null;
	status: 'UNREAD' | 'READING' | 'FINISHED' | 'SET_ASIDE';
};

export type BookSummary = {
	addedAt: string;
	authors: Array<Named>;
	cover: Cover | null;
	formats: Array<string>;
	id: string;
	libraryId: string;
	missing: boolean;
	series: Array<Series>;
	subtitle: string;
	title: string;
};

export type Continue = {
	book: BookSummary;
	editionId: string | null;
	totalProgression: number;
};

export type Copy = {
	copied: number;
	reason: 'storage-off' | 'no-space' | 'file-changed' | 'file-missing' | 'failed' | null;
	state: 'NONE' | 'COPYING' | 'READY' | 'FAILED';
};

export type Cover = {
	colors: Array<string>;
	key: string;
	ratio: number;
	thumbHash: string;
};

export type CreatedCredential = {
	credential: Credential;
	token: string;
};

export type Credential = {
	createdAt: string;
	expiresAt: string | null;
	id: string;
	kind: 'session' | 'app_token' | 'scan_token' | 'app_password' | 'api_key';
	label: string;
	lastUsedAt: string | null;
	rights: Array<'look' | 'read' | 'scan'>;
};

export type CredentialItem = {
	createdAt: string;
	current: boolean;
	expiresAt: string | null;
	id: string;
	kind: 'session' | 'app_token' | 'scan_token' | 'app_password' | 'api_key';
	label: string;
	lastUsedAt: string | null;
	rights: Array<'look' | 'read' | 'scan'>;
};

export type Credit = {
	id: string;
	name: string;
	role: string;
};

export type Edition = {
	files: Array<File>;
	format: string;
	id: string;
	pages: number | null;
};

export type File = {
	copy: Copy;
	id: string;
	missing: boolean;
	path?: string;
	position: number;
	problem: string | null;
	size: number;
};

export type FolderList = {
	folders: Array<{
		name: string;
		path: string;
	}>;
	more: boolean;
	parent: string;
	path: string;
};

export type Group = {
	books: number;
	id: string;
	name: string;
};

export type GroupPage = {
	items: Array<Group>;
	next: string | null;
	sources: Array<Source>;
};

export type Library = {
	books: number;
	editable: boolean;
	id: string;
	kind: 'EBOOK' | 'AUDIOBOOK';
	name: string;
	readableFiles?: number;
	sortBy: 'folders' | 'books';
	sources: Array<Source>;
	unread: number;
};

export type Named = {
	id: string;
	name: string;
};

export type NewAccount = {
	password: string;
	user: Account;
};

export type NewerPlace = {
	current: Place;
	detail: string;
	status: number;
	title: string;
	type: 'urn:almagest:problem:newer-place';
};

export type Place = {
	device: string;
	locator: Record<string, unknown> | null;
	totalProgression: number;
	updatedAt: string | null;
	version: number;
};

export type Problem = {
	detail: string;
	status: number;
	title: string;
	type: 'urn:almagest:problem:bad-query' | 'urn:almagest:problem:bad-cursor' | 'urn:almagest:problem:bad-request' | 'urn:almagest:problem:bad-series' | 'urn:almagest:problem:setup-needed' | 'urn:almagest:problem:sign-in-needed' | 'urn:almagest:problem:setup-not-near' | 'urn:almagest:problem:proxy-not-trusted' | 'urn:almagest:problem:method-not-allowed' | 'urn:almagest:problem:setup-done' | 'urn:almagest:problem:too-large' | 'urn:almagest:problem:not-json' | 'urn:almagest:problem:bad-username' | 'urn:almagest:problem:bad-email' | 'urn:almagest:problem:bad-rights' | 'urn:almagest:problem:bad-expiry' | 'urn:almagest:problem:username-used' | 'urn:almagest:problem:not-blocked' | 'urn:almagest:problem:not-a-reader' | 'urn:almagest:problem:bad-password' | 'urn:almagest:problem:csrf-needed' | 'urn:almagest:problem:not-allowed' | 'urn:almagest:problem:wrong-password' | 'urn:almagest:problem:too-many-tries' | 'urn:almagest:problem:not-found' | 'urn:almagest:problem:bad-label' | 'urn:almagest:problem:bad-kind' | 'urn:almagest:problem:bad-name' | 'urn:almagest:problem:folder-place' | 'urn:almagest:problem:folder-missing' | 'urn:almagest:problem:folder-used' | 'urn:almagest:problem:from-file' | 'urn:almagest:problem:storage-off' | 'urn:almagest:problem:too-many-lines' | 'urn:almagest:problem:internal' | 'urn:almagest:problem:bad-accept' | 'urn:almagest:problem:backup-running' | 'urn:almagest:problem:scan-running' | 'urn:almagest:problem:scan-not-running' | 'urn:almagest:problem:no-space' | 'urn:almagest:problem:file-changed' | 'urn:almagest:problem:file-missing' | 'urn:almagest:problem:newer-place' | 'urn:almagest:problem:bad-place' | 'urn:almagest:problem:copy-needed' | 'urn:almagest:problem:book-locked' | 'urn:almagest:problem:book-broken' | 'urn:almagest:problem:book-too-large' | 'urn:almagest:problem:book-unsupported';
};

export type ProblemKind = 'damaged' | 'locked' | 'too-large' | 'unsupported' | 'waiting' | 'missing' | 'no-cover' | 'no-author';

export type ProblemsPage = {
	counts: Record<string, number>;
	items: Array<{
		book: {
			id: string;
			title: string;
		} | null;
		format: string;
		id: string;
		kind: ProblemKind;
		path: string;
		reason: string;
	}>;
	next: string | null;
};

export type ScanRun = {
	changed: number;
	detail: string;
	finishedAt: string | null;
	folderId: string;
	id: string;
	lost: number;
	new: number;
	outcome: 'OK' | 'PARTIAL' | 'REJECTED_SHRINK' | 'REJECTED_EMPTY' | 'FAILED' | null;
	seen: number;
	startedAt: string;
};

export type SearchResult = {
	authors: Array<Group>;
	books: Array<BookSummary>;
	series: Array<Group>;
	sources: Array<Source>;
};

export type Series = {
	id: string;
	name: string;
	number: string;
};

export type ServerInfo = {
	apiKeys: number;
	apiKeysWithoutEnd: number;
	commit: string;
	https: boolean;
	refusedSignIns: number;
	signIns: number;
	trustedProxies: number;
	version: string;
};

export type ShelfCard = {
	book: BookSummary;
	books: number;
	folder: ShelfFolder | null;
	id: string;
	series: Named | null;
};

export type ShelfFolder = {
	folders: number;
	id: string;
	name: string;
	series: string | null;
};

export type ShelfPage = {
	items: Array<ShelfCard>;
	next: string | null;
	place: ShelfPlace | null;
	sources: Array<Source>;
};

export type ShelfPlace = {
	id: string;
	libraryId: string;
	name: string;
	parent: Named | null;
};

export type SignIn = {
	credential: Credential;
	user: User;
};

export type SignInRequest = {
	label?: string;
	password: string;
	username: string;
};

export type Source = {
	detail?: string;
	id: string;
	lastGoodScanAt: string | null;
	libraryId: string;
	path?: string;
	state: 'OK' | 'DEGRADED' | 'UNREACHABLE' | 'STALE' | 'NEVER_SCANNED';
};

export type StorageInfo = {
	copies: {
		bytes: number;
		count: number;
		maxBytes: number;
	};
	covers: {
		bytes: number;
	};
	database: {
		bytes: number;
	};
	free: number | null;
	minFree: number;
};

export type TokenSignIn = {
	credential: Credential;
	token: string;
	user: User;
};

export type User = {
	email: string;
	id: string;
	role: 'owner' | 'reader';
	username: string;
};

// The method and the path of each address.
export const addresses = {
	logIn: 'POST /api/v1/auth/login',
	logOut: 'POST /api/v1/auth/logout',
	getCurrentSignIn: 'GET /api/v1/auth/me',
	changeEmail: 'PATCH /api/v1/auth/me',
	changePassword: 'POST /api/v1/auth/password',
	setUpOwner: 'POST /api/v1/auth/setup',
	getAppToken: 'POST /api/v1/auth/token',
	listAuthors: 'GET /api/v1/authors',
	listBackups: 'GET /api/v1/backups',
	makeBackup: 'POST /api/v1/backups',
	listBooks: 'GET /api/v1/books',
	getBook: 'GET /api/v1/books/{id}',
	editBook: 'PATCH /api/v1/books/{id}',
	getBookState: 'GET /api/v1/books/{id}/state',
	saveBookState: 'PUT /api/v1/books/{id}/state',
	listCredentials: 'GET /api/v1/credentials',
	createCredential: 'POST /api/v1/credentials',
	deleteCredential: 'DELETE /api/v1/credentials/{id}',
	renewCredential: 'POST /api/v1/credentials/{id}/renew',
	getProgress: 'GET /api/v1/editions/{id}/progress',
	saveProgress: 'PUT /api/v1/editions/{id}/progress',
	getCopy: 'GET /api/v1/files/{id}/copy',
	startCopy: 'POST /api/v1/files/{id}/copy',
	getParts: 'GET /api/v1/files/{id}/parts',
	listFolders: 'POST /api/v1/folders',
	getHome: 'GET /api/v1/home',
	listLibraries: 'GET /api/v1/libraries',
	addLibrary: 'POST /api/v1/libraries',
	removeLibrary: 'DELETE /api/v1/libraries/{id}',
	getLibrary: 'GET /api/v1/libraries/{id}',
	renameLibrary: 'PATCH /api/v1/libraries/{id}',
	listProblems: 'GET /api/v1/problems',
	listScans: 'GET /api/v1/scans',
	startScan: 'POST /api/v1/scans',
	stopScan: 'DELETE /api/v1/scans/running',
	searchCatalog: 'POST /api/v1/search',
	listSeries: 'GET /api/v1/series',
	getServer: 'GET /api/v1/server',
	listShelf: 'GET /api/v1/shelf',
	getStorage: 'GET /api/v1/storage',
	clearCopies: 'DELETE /api/v1/storage/copies',
	listUsers: 'GET /api/v1/users',
	addReader: 'POST /api/v1/users',
	deleteReader: 'DELETE /api/v1/users/{id}',
	editReader: 'PATCH /api/v1/users/{id}',
	newReaderPassword: 'POST /api/v1/users/{id}/password',
} as const;

// What each address wants and answers.
export type Operations = {
	logIn: { body: SignInRequest; answer: SignIn };
	logOut: { answer: undefined };
	getCurrentSignIn: { answer: SignIn };
	changeEmail: { body: {
		email: string;
	}; answer: SignIn };
	changePassword: { body: {
		newPassword: string;
		oldPassword: string;
	}; answer: undefined };
	setUpOwner: { body: {
		email?: string;
		password: string;
		username: string;
	}; answer: User };
	getAppToken: { body: SignInRequest; answer: TokenSignIn };
	listAuthors: { query?: { library?: string; after?: string; limit?: number }; answer: GroupPage };
	listBackups: { answer: Backups };
	makeBackup: { answer: Backups };
	listBooks: { query?: { library?: string; author?: string; series?: string; order?: 'title' | 'added' | 'series'; after?: string; limit?: number }; answer: BookPage };
	getBook: { path: { id: string }; answer: Book };
	editBook: { path: { id: string }; body: {
		series?: {
			name: string;
			number?: string;
		} | null;
		seriesFromFile?: boolean;
	}; answer: Book };
	getBookState: { path: { id: string }; answer: BookState };
	saveBookState: { path: { id: string }; body: {
		favorite?: boolean;
		status?: 'UNREAD' | 'READING' | 'FINISHED' | 'SET_ASIDE';
	}; answer: BookState };
	listCredentials: { answer: {
		items: Array<CredentialItem>;
	} };
	createCredential: { body: {
		expiresInDays?: 30 | 90 | 365 | null;
		kind: 'scan_token' | 'app_password' | 'api_key';
		label: string;
		rights?: Array<'look' | 'read' | 'scan'>;
	}; answer: CreatedCredential };
	deleteCredential: { path: { id: string }; answer: undefined };
	renewCredential: { path: { id: string }; answer: CreatedCredential };
	getProgress: { path: { id: string }; answer: Place };
	saveProgress: { path: { id: string }; body: {
		baseVersion: number;
		locator: Record<string, unknown>;
		totalProgression: number;
	}; answer: Place };
	getCopy: { path: { id: string }; answer: Copy };
	startCopy: { path: { id: string }; answer: Copy };
	getParts: { path: { id: string }; answer: BookParts };
	listFolders: { body: {
		path?: string;
	}; answer: FolderList };
	getHome: { answer: {
		continue: Array<Continue>;
		libraries: Array<Library>;
		newest: Array<BookSummary>;
	} };
	listLibraries: { answer: {
		items: Array<Library>;
	} };
	addLibrary: { body: {
		kind: 'EBOOK' | 'AUDIOBOOK';
		name: string;
		path: string;
		textFiles?: boolean;
	}; answer: Library };
	removeLibrary: { path: { id: string }; answer: undefined };
	getLibrary: { path: { id: string }; answer: Library };
	renameLibrary: { path: { id: string }; body: {
		name?: string;
		sortBy?: 'folders' | 'books';
	}; answer: Library };
	listProblems: { query?: { kind?: ProblemKind; after?: string; limit?: number }; answer: ProblemsPage };
	listScans: { answer: {
		items: Array<ScanRun>;
		running: ActiveScan | null;
	} };
	startScan: { body: {
		accept?: number;
		id?: string;
	}; answer: {
		running: ActiveScan | null;
	} };
	stopScan: { answer: undefined };
	searchCatalog: { body: {
		library?: string;
		limit?: number;
		text: string;
	}; answer: SearchResult };
	listSeries: { query?: { library?: string; after?: string; limit?: number }; answer: GroupPage };
	getServer: { answer: ServerInfo };
	listShelf: { query?: { library?: string; view?: 'folders' | 'series'; folder?: string; order?: 'title' | 'added'; after?: string; limit?: number }; answer: ShelfPage };
	getStorage: { answer: StorageInfo };
	clearCopies: { answer: StorageInfo };
	listUsers: { answer: {
		items: Array<Account>;
	} };
	addReader: { body: {
		username: string;
	}; answer: NewAccount };
	deleteReader: { path: { id: string }; answer: undefined };
	editReader: { path: { id: string }; body: {
		blocked: boolean;
	}; answer: Account };
	newReaderPassword: { path: { id: string }; answer: NewAccount };
};
