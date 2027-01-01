<script lang="ts">
	import type { Snippet } from 'svelte';

	// One of several choices, drawn as a pill. The radio itself stays in the order of the keyboard.
	let { name, value, checked, onchange, children }: {
		name: string;
		value: string;
		checked: boolean;
		onchange: () => void;
		children: Snippet;
	} = $props();
</script>

<label>
	<input type="radio" {name} {value} {checked} {onchange} />
	<span>{@render children()}</span>
</label>

<style>
	input {
		position: absolute;
		width: 1px;
		height: 1px;
		margin: 0;
		clip-path: inset(50%);
	}

	label {
		min-width: 0;
		cursor: pointer;
	}

	span {
		display: grid;
		place-items: center;
		min-width: var(--tap-min);
		min-height: var(--tap-min);
		/* Less room at the sides on a small phone, so that the word stays in one piece at twice the text size. */
		padding: var(--space-1) min(var(--space-3), 3vw);
		border-radius: var(--radius-pill);
		overflow-wrap: normal;
	}

	input:checked + span {
		background: var(--selection-glass);
		color: var(--accent-strong);
		box-shadow: inset 0 0 0 1px var(--accent);
	}

	input:focus-visible + span {
		outline: 2px solid var(--focus-ring);
		outline-offset: var(--space-1);
	}
</style>
