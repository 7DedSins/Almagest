<script lang="ts">
	import { reading } from './prefs.svelte.js';

	// A book with fixed pages has no letters that can grow.
	let { fixed = false }: { fixed?: boolean } = $props();

	const papers = [['paper', 'Light'], ['sepia', 'Sepia'], ['dusk', 'Dark'], ['black', 'Black']] as const;
	const fonts = [['book', 'As in the book'], ['literata', 'Literata'], ['atkinson', 'Atkinson'], ['dyslexic', 'OpenDyslexic']] as const;
	const flows = [['pages', 'Pages'], ['scroll', 'Scrolling']] as const;
	const prefs = $derived(reading.value);
	const id = $props.id();
</script>

<div class="controls">
	<div class="row" role="group" aria-labelledby={id + 'paper'}>
		<span id={id + 'paper'}>Paper</span>
		<div class="choices">
			{#each papers as [paper, label] (paper)}
				<button type="button" data-page-theme={paper} aria-pressed={prefs.paper === paper} onclick={() => reading.choose({ paper })}>{label}</button>
			{/each}
		</div>
	</div>
	{#if fixed}
		<p>This book has fixed pages. Letters and margins cannot be changed.</p>
	{:else}
		<div class="row">
			<label for={id + 'size'}>Letters</label>
			<input id={id + 'size'} type="range" min="70" max="200" step="10" value={prefs.size} aria-valuetext={prefs.size + ' percent'}
				oninput={(event) => reading.choose({ size: event.currentTarget.valueAsNumber })} />
			<span class="value" aria-hidden="true">{prefs.size} %</span>
		</div>
		<div class="row">
			<label for={id + 'font'}>Font</label>
			<select id={id + 'font'} value={prefs.font} onchange={(event) => {
				const font = fonts.find(([name]) => name === event.currentTarget.value);
				if (font) reading.choose({ font: font[0] });
			}}>
				{#each fonts as [font, label] (font)}<option value={font}>{label}</option>{/each}
			</select>
		</div>
		<div class="row">
			<label for={id + 'lines'}>Lines</label>
			<!-- 0 is "as in the book", 1 is 1.2 and 11 is 2.2. -->
			<input id={id + 'lines'} type="range" min="0" max="11" step="1" value={prefs.lines ? Math.round(prefs.lines * 10) - 11 : 0}
				aria-valuetext={prefs.lines ? String(prefs.lines) : 'As in the book'}
				oninput={(event) => {
					const step = event.currentTarget.valueAsNumber;
					reading.choose({ lines: step ? (step + 11) / 10 : 0 });
				}} />
			<span class="value" aria-hidden="true">{prefs.lines || 'Book'}</span>
		</div>
		<div class="row">
			<label for={id + 'margins'}>Margins</label>
			<input id={id + 'margins'} type="range" min="0" max="4" step="1" value={prefs.margins} aria-valuetext={`${prefs.margins + 1} of 5`}
				oninput={(event) => reading.choose({ margins: event.currentTarget.valueAsNumber })} />
			<span class="value" aria-hidden="true">{prefs.margins + 1}</span>
		</div>
		<div class="row" role="group" aria-labelledby={id + 'flow'}>
			<span id={id + 'flow'}>Move by</span>
			<div class="choices">
				{#each flows as [flow, label] (flow)}
					<button type="button" aria-pressed={prefs.flow === flow} onclick={() => reading.choose({ flow })}>{label}</button>
				{/each}
			</div>
		</div>
	{/if}
	<button class="reset" type="button" onclick={() => reading.reset()}>Back to normal</button>
</div>

<style>
	.controls { display: flex; flex-direction: column; gap: var(--space-2); }
	p { margin: 0; color: var(--text-muted); }

	/* The name stands beside its choices, and above them when the letters are large. So the words of the book stay in view on a phone. */
	.row { display: flex; flex-wrap: wrap; align-items: center; gap: 0 var(--space-3); min-height: var(--tap-min); }
	.row > :first-child { flex: 0 0 4rem; color: var(--text-muted); }
	.row > :nth-child(2) { flex: 1 1 9rem; min-width: 0; }
	.value { flex: 0 0 3rem; text-align: end; color: var(--text-muted); font-size: var(--text-label); font-variant-numeric: tabular-nums; }
	.choices { display: flex; flex-wrap: wrap; gap: .4rem; }

	input { accent-color: var(--accent); min-height: var(--tap-min); margin: 0; }

	button, select {
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		max-width: 100%;
		padding: var(--space-1) var(--space-3);
		border: 1px solid var(--border-control);
		border-radius: var(--radius-md);
		background: var(--surface);
		color: var(--text);
	}

	button { cursor: pointer; }
	.choices button { padding-inline: clamp(.4rem, 2.4vw, .75rem); font-size: clamp(.875rem, 3.9vw, 1rem); }
	button[data-page-theme] { background: var(--page-bg); color: var(--page-text); }
	button[aria-pressed='true'] { box-shadow: 0 0 0 2px var(--surface), 0 0 0 4px var(--accent); }
	.reset { align-self: start; }
</style>
