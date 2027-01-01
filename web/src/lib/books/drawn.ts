// One seed gives the same sequence on every visit, including for titles outside ASCII.
export function seeded(text: string): () => number {
	let seed = 2166136261;

	for (const letter of text) {
		seed = Math.imul(seed ^ (letter.codePointAt(0) ?? 0), 16777619);
	}

	return () => {
		seed = Math.imul(seed ^ (seed >>> 15), 2246822507);
		seed ^= seed >>> 13;
		return (seed >>> 0) / 4294967296;
	};
}

export function drawn(title: string) {
	const next = seeded(title);
	const hue = Math.floor(next() * 360);
	const shift = (hue + 65) % 360;
	const pattern = Math.floor(next() * 4);
	const moon = 30 + next() * 60;
	const mountains = Array.from({ length: 4 }, (_, i) => {
		const y = 100 + i * 14;
		return `M0 ${y} L${20 + next() * 20} ${y - 33 - next() * 15} L65 ${y - 6} L${85 + next() * 15} ${y - 32} L120 ${y - 4} V180 H0Z`;
	});
	const rays = Array.from({ length: 9 }, (_, i) => {
		const angle = i * .7 + moon / 30;
		return { x: 60 + 75 * Math.cos(angle), y: 84 + 75 * Math.sin(angle), width: 1 + next() * 4 };
	});
	const stars = Array.from({ length: 14 }, () => ({
		x: next() * 120, y: next() * 112, radius: .4 + next() * .8, opacity: .3 + next() * .6
	}));

	return {
		pattern, moon, mountains, rays, stars,
		top: `hsl(${hue} 45% 29%)`,
		bottom: `hsl(${shift} 50% 12%)`,
		light: `hsl(${shift} 70% 79%)`
	};
}
