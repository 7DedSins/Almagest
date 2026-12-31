import { expect, it } from 'vitest';
// ?raw gives the file as one long text. package-lock.json lists every package with its version and licence.
import lockText from '../package-lock.json?raw';

type Package = { name: string; version: string; license?: string };
type LockPackage = { version?: string; license?: string };

// These licences let anyone use the code without having to publish their own. All others need a person to look.
const allowedLicences = ['MIT', 'Apache-2.0', 'ISC', 'BSD-2-Clause', 'BSD-3-Clause', '0BSD'];

// "left-pad" 1.3.0 with GPL-3.0 gives ["left-pad 1.3.0: GPL-3.0"]. No problems gives [].
function findProblems(packages: Package[]): string[] {
	return packages.flatMap(({ name, version, license }) => {
		// These two are MPL-2.0. lightningcss only runs while the web app is built, and axe-core only in the browser tests on GitHub.
		// Neither is in the finished app.
		const allowed = allowedLicences.includes(license ?? '') ||
			(license === 'MPL-2.0' && (name === 'axe-core' || name === 'lightningcss' || name.startsWith('lightningcss-')));

		return allowed ? [] : [`${name} ${version}: ${license ?? 'no licence'}`];
	});
}

// MIT passes, while GPL-3.0, no licence, and MPL-2.0 on another package need review.
it('finds packages with licences that need review', () => {
	const packages: Package[] = [
		{ name: 'small-mit', version: '1.0.0', license: 'MIT' },
		{ name: 'left-pad', version: '1.3.0', license: 'GPL-3.0' },
		{ name: 'missing', version: '2.0.0' },
		{ name: 'other', version: '3.0.0', license: 'MPL-2.0' },
		{ name: 'lightningcss-linux-x64-gnu', version: '1.0.0', license: 'MPL-2.0' },
		{ name: 'axe-core', version: '1.0.0', license: 'MPL-2.0' },
		{ name: 'axe-core-plugin', version: '1.0.0', license: 'MPL-2.0' }
	];

	expect(findProblems(packages)).toEqual([
		'left-pad 1.3.0: GPL-3.0',
		'missing 2.0.0: no licence',
		'other 3.0.0: MPL-2.0',
		'axe-core-plugin 1.0.0: MPL-2.0'
	]);
});

// More than 50 packages must be found first. An empty list would have no problems either.
it('allows every package in the web lockfile', () => {
	const lock: { packages: Record<string, LockPackage> } = JSON.parse(lockText);
	const packages = Object.entries(lock.packages)
		// The key "" is the web app itself.
		.filter(([key]) => key !== '')
		// "node_modules/vitest/node_modules/obug" gives "obug", the part after the last "node_modules/".
		.map(([key, entry]) => ({
			name: key.slice(key.lastIndexOf('node_modules/') + 'node_modules/'.length),
			version: entry.version ?? 'unknown',
			license: entry.license
		}));

	expect(packages.length).toBeGreaterThan(50);
	expect(findProblems(packages)).toEqual([]);
});
