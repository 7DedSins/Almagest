import { Problem } from '#lib/api/client.js';
import type { Copy } from '#lib/api/types.js';

export function copyMessage(reason: Copy['reason'], owner: boolean): string {
	switch (reason) {
		case 'storage-off':
			return 'The storage with this book does not answer. Try again when it is connected.';
		case 'no-space':
			return owner
				? 'The server has no room for a copy of this book. Free some space on its data disk.'
				: 'The server has no room for a copy of this book. Tell the owner of the server.';
		case 'file-changed':
			return 'The file changed since the last scan. Scan the library, then try again.';
		case 'file-missing':
			return 'The file is not in its folder any more.';
		default:
			return 'The copy did not work. The log of the server has the reason.';
	}
}

export class CopyFailure extends Problem {
	constructor(readonly reason: Copy['reason']) {
		super(reason ?? 'failed', 0, '');
	}
}
