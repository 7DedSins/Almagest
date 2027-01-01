import { ask } from '#lib/api/client.js';
import type { Copy } from '#lib/api/types.js';
import { CopyFailure } from '#lib/books/copy-message.js';

export async function waitForCopy(id: string, { signal, onprogress }: {
	signal: AbortSignal;
	onprogress?: (copy: Copy) => void;
}): Promise<void> {
	const request = { path: { id } };
	let copy = await ask('startCopy', request, signal);

	while (copy.state === 'COPYING' || copy.state === 'NONE') {
		onprogress?.(copy);
		await new Promise<void>((resolve, reject) => {
			signal.throwIfAborted();
			const abort = () => {
				clearTimeout(timer);
				reject(signal.reason);
			};
			const timer = setTimeout(() => {
				signal.removeEventListener('abort', abort);
				resolve();
			}, 1000);
			signal.addEventListener('abort', abort, { once: true });
		});
		copy = await ask('getCopy', request, signal);
	}

	if (copy.state === 'FAILED') throw new CopyFailure(copy.reason);
}
