import type { Library, ScanRun, Source } from '#lib/api/types.js';
import { count } from '#lib/ui/words.js';

// How a storage is, in few words. SourceNotice.svelte has the long sentences.
export const storageWords: Record<Source['state'], string> = {
	OK: 'Everything is fine',
	UNREACHABLE: 'Storage does not answer',
	STALE: 'Many files were gone at the last scan',
	DEGRADED: 'Some folders could not be read',
	NEVER_SCANNED: 'Not scanned yet'
};

// A library can have several folders. The worst one decides what is said about the library.
export function worstState({ sources }: Library): Source['state'] {
	const worstFirst = ['UNREACHABLE', 'STALE', 'NEVER_SCANNED', 'DEGRADED'] as const;

	return worstFirst.find((state) => sources.some((source) => source.state === state)) ?? 'OK';
}

// outcome says what came out of a scan.
export function outcome(run: ScanRun, running = false): string {
	if (running) {
		return 'Running now';
	}

	switch (run.outcome) {
		case 'OK':
			return 'Everything was read';
		case 'PARTIAL':
			return 'Some folders could not be read';
		case 'REJECTED_SHRINK':
			return `${count(run.lost, 'file')} ${run.lost === 1 ? 'was' : 'were'} gone, so nothing was changed`;
		case 'REJECTED_EMPTY':
			return 'The folder was empty, so nothing was changed';
		case 'FAILED':
		case null:
			return 'Did not finish';
	}
}

// waitingRun gives the scan of a folder after which a person must say whether the files are really gone, or undefined.
// The list is as the server sends it, the newest first.
export function waitingRun(runs: ScanRun[], folderId: string): ScanRun | undefined {
	// A stopped scan says nothing about whether the files are still there.
	const latest = runs.find((run) => run.folderId === folderId && run.outcome !== 'FAILED' && run.outcome !== null);

	return latest?.outcome === 'REJECTED_SHRINK' || latest?.outcome === 'REJECTED_EMPTY' ? latest : undefined;
}
