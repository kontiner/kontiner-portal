<script lang="ts">
	import { linePath, ticks, type Kind } from './chart.ts';
	import { formatClock } from './time.ts';
	import { formatBytes, formatUsedCores } from './units.ts';
	import type { UsageSeries } from './api.ts';

	interface Props {
		title: string;
		kind: Kind;
		series: UsageSeries;
		/** When a value is from. */
		at: (i: number) => number;
	}
	let { title, kind, series, at }: Props = $props();

	const height = 132;
	const top = 6; // half a label
	const left = 64;
	let width = $state(0);
	/** The value that the pointer or the keyboard is on. */
	let on = $state<number>();

	const values = $derived(series.values);
	const last = $derived(values.length - 1);
	const axis = $derived(ticks(Math.max(0, ...values.map((v) => v ?? 0)), kind));
	const x = $derived((i: number) => left + (i / last) * Math.max(0, width - left - 6));
	const y = $derived((v: number) => height - (v / axis[axis.length - 1]) * (height - top));
	const format = $derived(kind === 'cpu' ? formatUsedCores : formatBytes);
	const text = $derived((i: number) => {
		const v = values[i];
		return v === null ? 'Unknown' : format(v) + (series.partial.includes(i) ? ', partial' : '');
	});

	function point(e: PointerEvent & { currentTarget: HTMLElement }) {
		const px = e.clientX - e.currentTarget.getBoundingClientRect().left;
		on = Math.min(last, Math.max(0, Math.round(((px - left) / (width - left - 6)) * last)));
	}
	function key(e: KeyboardEvent) {
		const to = { ArrowLeft: (on ?? last) - 1, ArrowRight: (on ?? last) + 1, Home: 0, End: last }[e.key];
		if (to === undefined) return;
		e.preventDefault();
		on = Math.min(last, Math.max(0, to));
	}
</script>

<figure class="min-w-0 rounded-lg border border-stone-200 bg-white p-4 dark:border-stone-800 dark:bg-stone-900">
	<figcaption class="mb-3 text-sm font-medium">{title}</figcaption>
	{#if values.every((v) => v === null)}
		<p class="text-sm text-stone-500 dark:text-stone-400">Nothing was recorded in the last hour.</p>
	{:else}
		<div
			bind:clientWidth={width}
			class="relative text-xs text-stone-500 dark:text-stone-400"
			role="slider"
			tabindex="0"
			aria-label={title}
			aria-valuemin={0}
			aria-valuemax={last}
			aria-valuenow={on ?? last}
			aria-valuetext={`${formatClock(at(on ?? last))}: ${text(on ?? last)}`}
			onpointermove={point}
			onpointerdown={point}
			onpointerleave={() => (on = undefined)}
			onfocus={() => (on ??= last)}
			onblur={() => (on = undefined)}
			onkeydown={key}
		>
			<svg {width} height={height + 24} class="block" aria-hidden="true">
				{#each axis as t (t)}
					<line x1={left} x2={width} y1={y(t)} y2={y(t)} class="stroke-stone-200 dark:stroke-stone-800" />
					<text x={left - 8} y={y(t)} dy="0.32em" text-anchor="end" class="fill-current tabular-nums">{format(t)}</text>
				{/each}
				{#each [0, last / 2, last] as i (i)}
					<text x={x(i)} y={height + 18} text-anchor={i === 0 ? 'start' : i === last ? 'end' : 'middle'} class="fill-current tabular-nums"
						>{formatClock(at(i))}</text
					>
				{/each}
				{#if on !== undefined}
					<line x1={x(on)} x2={x(on)} y1={top} y2={height} class="stroke-stone-400 dark:stroke-stone-500" />
				{/if}
				<path
					d={linePath(values, x, y)}
					fill="none"
					stroke-width="2"
					stroke-linecap="round"
					stroke-linejoin="round"
					class="stroke-[#257de0] dark:stroke-[#338ced]"
				/>
				{#if on !== undefined && values[on] !== null}
					<circle
						cx={x(on)}
						cy={y(values[on] ?? 0)}
						r="4"
						stroke-width="2"
						class="fill-[#257de0] stroke-white dark:fill-[#338ced] dark:stroke-stone-900"
					/>
				{/if}
			</svg>
			{#if on !== undefined}
				<p
					class="pointer-events-none absolute top-0 rounded-md border border-stone-200 bg-white px-2 py-1 whitespace-nowrap shadow-sm dark:border-stone-700 dark:bg-stone-800"
					style:left={on <= last / 2 ? `${x(on) + 10}px` : undefined}
					style:right={on > last / 2 ? `${width - x(on) + 10}px` : undefined}
				>
					<strong class="block text-sm text-stone-900 dark:text-stone-100">{text(on)}</strong>
					{formatClock(at(on))}
				</p>
			{/if}
		</div>
	{/if}
</figure>
