<script lang="ts">
	import { onMount } from 'svelte';
	import { seeded } from '#lib/books/drawn.js';
	import { sky } from './sky.svelte.js';

	let canvas: HTMLCanvasElement;

	onMount(() => {
		const context = canvas.getContext('2d');

		if (!context) return;

		const paint = context;
		const root = document.documentElement;
		const motion = matchMedia('(prefers-reduced-motion: reduce)');
		const phone = matchMedia('(width < 37.5em)');
		const next = seeded('almagest');
		const stars = Array.from({ length: 170 }, () => ({
			x: next(), y: next(), radius: next() ** 3 * 1.5 + .35,
			light: .25 + next() * .65, phase: next() * 2 * Math.PI
		}));
		let frame = 0;
		let last = 0;
		let elapsed = 0;
		let rate = 1;
		let colour = '';

		function draw(time: number) {
			const { width, height } = canvas.getBoundingClientRect();

			if (!width || !height) return;

			const density = Math.min(devicePixelRatio || 1, 2);
			const pixelsWide = Math.round(width * density);
			const pixelsHigh = Math.round(height * density);

			if (canvas.width !== pixelsWide || canvas.height !== pixelsHigh) {
				canvas.width = pixelsWide;
				canvas.height = pixelsHigh;
			}

			paint.setTransform(density, 0, 0, density, 0, 0);
			paint.clearRect(0, 0, width, height);
			paint.fillStyle = colour;

			for (let i = 0; i < (phone.matches ? 90 : 170); i++) {
				const star = stars[i];
				const y = (star.y * height + time * .0022) % height;
				const opacity = Math.max(.08, Math.min(1, star.light + Math.sin(time / 900 + star.phase) * .16));
				paint.globalAlpha = opacity * rate;
				paint.beginPath();
				paint.arc(star.x * width, y, star.radius, 0, 2 * Math.PI);
				paint.fill();

				if (star.radius > 1.5) {
					paint.globalAlpha *= .12;
					paint.beginPath();
					paint.arc(star.x * width, y, star.radius * 4, 0, 2 * Math.PI);
					paint.fill();
				}
			}
		}

		function animate(time: number) {
			if (!last) last = time;

			if (time - last >= 67) {
				elapsed += time - last;
				draw(elapsed);
				last = time;
			}

			frame = requestAnimationFrame(animate);
		}

		function refresh() {
			cancelAnimationFrame(frame);
			last = 0;

			if (document.hidden || root.dataset.theme === 'parchment') return;

			const styles = getComputedStyle(root);
			rate = Number(styles.getPropertyValue('--ambient-rate')) || 1;
			colour = styles.getPropertyValue('--star').trim();
			draw(motion.matches ? 0 : elapsed);

			if (!motion.matches) frame = requestAnimationFrame(animate);
		}

		const theme = new MutationObserver(refresh);
		theme.observe(root, { attributes: true, attributeFilter: ['data-theme'] });
		document.addEventListener('visibilitychange', refresh);
		window.addEventListener('resize', refresh);
		motion.addEventListener('change', refresh);
		refresh();

		return () => {
			cancelAnimationFrame(frame);
			theme.disconnect();
			document.removeEventListener('visibilitychange', refresh);
			window.removeEventListener('resize', refresh);
			motion.removeEventListener('change', refresh);
		};
	});
</script>

<div class="wash" aria-hidden="true" style:--tint={sky.tint}></div>
<canvas bind:this={canvas} aria-hidden="true"></canvas>

<style>
	.wash, canvas {
		position: fixed;
		inset: 0;
		width: 100%;
		height: 100%;
		pointer-events: none;
	}

	.wash {
		background:
			radial-gradient(60% 50% at 82% 4%, color-mix(in srgb, var(--tint, var(--wash-tint)) 10%, transparent), transparent 70%),
			radial-gradient(55% 45% at 12% 22%, var(--wash-blue), transparent 70%),
			radial-gradient(90% 60% at 50% 110%, var(--wash-violet), transparent 70%);
	}

	:global([data-theme='amoled']) .wash { opacity: .4; }
	:global([data-theme='parchment']) .wash, :global([data-theme='parchment']) canvas { display: none; }
</style>
