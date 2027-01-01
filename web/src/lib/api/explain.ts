import { Problem, type ProblemKind } from './client';

const general = 'Something went wrong. Try again in a moment.';
// TypeScript is red when the server gets a new kind and this list does not have it.
const messages: Record<ProblemKind, string> = {
	'bad-query': 'This address has a setting Almagest cannot use. Open the page again from the menu.',
	'bad-cursor': 'This part of the list has moved. Start again from the first page.',
	'bad-request': 'Almagest could not read the request. Open the page again and try once more.',
	'setup-needed': 'This server has no account yet. Open Almagest from your own network and make the first account.',
	'sign-in-needed': 'You need to sign in. Sign in and try again.',
	'setup-not-near': 'Open Almagest from your home network, from the computer it runs on, or through a VPN. Then make the account.',
	'bad-email': 'This is not an email address. Enter an email address or leave it empty.',
	'bad-rights': 'Choose at least one right for an API key. Leave rights out for other sign-ins.',
	'bad-expiry': 'Choose 30, 90 or 365 days or no end for an API key. Leave expiry out for other sign-ins.',
	'proxy-not-trusted': 'Almagest does not know this reverse proxy. Ask the owner to check the server settings.',
	'method-not-allowed': 'This action is not available here. Open the page again and try once more.',
	'setup-done': 'This server already has an account. You can sign in now.',
	'too-large': 'This request is too large. Enter less text and try again.',
	'not-json': 'Almagest could not read the request. Open the page again and try once more.',
	'bad-username': 'A user name can have letters from a to z, digits and the signs . _ - @.',
	'username-used': 'This user name is taken, perhaps by a blocked account. Choose another one.',
	'not-blocked': 'Block this reader first. Then the account can be deleted.',
	'not-a-reader': 'This is the account of an owner. It cannot be changed here.',
	'bad-password': 'A password needs at least 8 characters and must not be the user name.',
	'csrf-needed': 'Almagest could not tell where this action came from. Open its page directly and try again.',
	'not-allowed': 'Use a sign-in that has permission for this action.',
	'wrong-password': 'The user name or the password is wrong.',
	'too-many-tries': 'There were too many tries. Wait a few minutes before trying again.',
	'not-found': 'This item could not be found. Open the list again to see what is there now.',
	'bad-label': 'A name needs 1 to 100 characters.',
	'bad-kind': 'Almagest cannot use this type. Choose one of the types shown on the page.',
	'bad-name': 'A library needs a name with 1 to 100 characters. Enter a name and try again.',
	'bad-series': 'A series needs a name of 1 to 200 characters. Its number can be 2 or 2.5, or empty.',
	'folder-place': 'Almagest cannot use this folder. Choose a folder from the list.',
	'folder-missing': 'Almagest could not find this folder. Check that its storage is connected.',
	'folder-used': 'This folder is already part of a library of this type. Choose a different folder.',
	'from-file': 'This library is set up in the server settings file. It can only be changed there.',
	'storage-off': 'The storage does not answer. Try again when it is connected.',
	'too-many-lines': 'Too many apps are listening for changes. Wait a moment and try again.',
	'internal': 'Something went wrong on the server. If it happens again, ask the owner to check the server log.',
	'bad-accept': 'Almagest could not accept that number of lost files. Check the latest scan for this folder.',
	'backup-running': 'A backup is already running. Wait for it to finish and try again.',
	'scan-running': 'A scan is already running. Wait for it to finish and try again.',
	'scan-not-running': 'There is no scan to stop here. If you started it on the server, stop it there.',
	'no-space': 'The server has no room for a copy of this book. Ask the owner to free some space.',
	'file-changed': 'The file changed since the last scan. Scan the library, then try again.',
	'file-missing': 'The file is not in its folder any more.',
	'newer-place': 'Another device saved a newer place in this book. Open the book again to see it.',
	'bad-place': 'Almagest could not save this place in the book.',
	'copy-needed': 'The book is not on this server yet. Start the copy and wait for it to finish.',
	'book-locked': 'This book is locked by the shop that sold it. Almagest cannot open it, and never removes a lock.',
	'book-broken': 'This book is damaged. Replace it with a working copy and scan the library again.',
	'book-too-large': 'This book or one of its parts is too large to open. Try a smaller copy.',
	'book-unsupported': 'The web reader cannot open this book. Try a supported EPUB or KEPUB copy.',
	'no-answer': 'Almagest did not answer. Look at your connection and try again.'
};

// explain gives a sentence for people. The texts of the server are only used for kinds that are newer than this page.
export function explain(problem: unknown): string {
	if (!(problem instanceof Problem)) {
		return general;
	}

	if (problem.kind === 'too-many-tries' && problem.retryAfter !== null) {
		// 841 seconds are 15 minutes, because after 14 it would still be too early.
		const minutes = Math.max(1, Math.ceil(problem.retryAfter / 60));

		return `There were too many tries. Wait ${minutes} ${minutes === 1 ? 'minute' : 'minutes'} before trying again.`;
	}

	if (Object.hasOwn(messages, problem.kind)) {
		return messages[problem.kind as ProblemKind];
	}

	return problem.detail.trim() ? problem.detail : general;
}
