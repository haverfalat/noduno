<script lang="ts">
	import { tick, onDestroy, type Snippet } from 'svelte';
	import { MousePointer2 } from 'lucide-svelte';

	let { canvas, enabled, send, children }: {
		canvas: HTMLCanvasElement | null;
		enabled: boolean;
		send: (frame: Record<string, unknown>) => void;
		children: Snippet;
	} = $props();

	let surface: HTMLDivElement;
	let input = $state<HTMLInputElement>();
	let keyboard = $state(false);
	let drag = $state(false);
	let text = $state('');
	let x = $state(0.5), y = $state(0.5);
	let left = $state(0), top = $state(0), width = $state(0), height = $state(0);
	let active: number | null = null;
	let previousX = 0, previousY = 0, distance = 0;

	$effect(() => {
		const el = canvas;
		if (!el || !surface) return;
		const measure = () => {
			const rect = el.getBoundingClientRect(), area = surface.getBoundingClientRect();
			left = rect.left - area.left; top = rect.top - area.top;
			width = rect.width; height = rect.height;
		};
		const observer = new ResizeObserver(measure);
		observer.observe(el); observer.observe(surface);
		const viewport = el.closest<HTMLElement>("[data-screen-viewport]");
		viewport?.addEventListener("scroll", measure);
		return () => { observer.disconnect(); viewport?.removeEventListener("scroll",measure); };
	});

	function mouse(action: string, button = 'left') { send({ kind: 'mouse', action, button, x, y }); }
	function click(button: string) { mouse('down', button); mouse('up', button); }
	function endDrag() { if (drag) mouse('up'); drag = false; }
	function reset() { endDrag(); active = null; keyboard = false; text = ''; }
	onDestroy(reset);
	$effect(() => { if (!enabled) reset(); });

	function start(e: PointerEvent) {
		if (!enabled || active !== null) return;
		active = e.pointerId; previousX = e.clientX; previousY = e.clientY; distance = 0;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
	}
	function move(e: PointerEvent) {
		if (active !== e.pointerId || !enabled) return;
		const dx = e.clientX - previousX, dy = e.clientY - previousY;
		previousX = e.clientX; previousY = e.clientY;
		distance += Math.hypot(dx, dy);
		x = Math.max(0, Math.min(1, x + dx / Math.max(1,width)));
		y = Math.max(0, Math.min(1, y + dy / Math.max(1,height)));
		const viewport = canvas?.closest<HTMLElement>('[data-screen-viewport]');
		if (viewport && canvas) {
			const rect = canvas.getBoundingClientRect(), view = viewport.getBoundingClientRect();
			const px = rect.left + x * rect.width, py = rect.top + y * rect.height;
			viewport.scrollBy(px - Math.max(view.left+12, Math.min(view.right-12, px)), py - Math.max(view.top+12, Math.min(view.bottom-12, py)));
		}
		mouse('move');
	}
	function finish(e: PointerEvent) {
		if (active !== e.pointerId) return;
		active = null;
		if (enabled && distance < 6 && !drag && e.type === 'pointerup') click('left');
		if (e.type !== 'pointerup') endDrag();
	}
	async function toggleKeyboard() {
		keyboard = !keyboard;
		if (keyboard) { await tick(); input?.focus(); }
	}
	function submit(e: SubmitEvent) {
		e.preventDefault();
		if (!enabled) return;
		if (text) { send({ kind: 'key', action: 'char', text }); text = ''; }
		else send({ kind: 'key', action: 'key', key: 'Return' });
		input?.focus();
	}
</script>

<svelte:window onblur={reset} />
<svelte:document onvisibilitychange={() => { if (document.hidden) reset(); }} />
<div class="relative flex min-h-0 flex-1">
	{@render children()}
	<div bind:this={surface} class={["pad absolute inset-0 touch-none select-none", { enabled }]}
		role="application" aria-label="Remote touchpad. Slide to move, tap to click."
		onpointerdown={start} onpointermove={move} onpointerup={finish}
		onpointercancel={finish} onlostpointercapture={finish} oncontextmenu={(e) => e.preventDefault()}>
		{#if enabled}
			<span class="absolute pointer-events-none text-white drop-shadow-md" style:left={left + x * width + 'px'} style:top={top + y * height + 'px'}>
				<MousePointer2 size={20} fill="black" />
			</span>
		{/if}
	</div>
</div>
<div class="touch-tools border-t border-border bg-surface px-2">
	<div class="flex gap-2 overflow-x-auto whitespace-nowrap">
		<button disabled={!enabled} aria-pressed={drag} onclick={() => { if (drag) endDrag(); else { mouse('down'); drag = true; } }}>{drag ? 'Release drag' : 'Drag'}</button>
		<button disabled={!enabled || drag} onclick={() => click('right')}>Right click</button>
		<button disabled={!enabled} aria-expanded={keyboard} onclick={toggleKeyboard}>Keyboard</button>
		{#each [1,-1] as dy}
			<button disabled={!enabled} onclick={() => send({ kind: 'scroll', x, y, dx: 0, dy })}>Scroll {dy > 0 ? 'up' : 'down'}</button>
		{/each}
	</div>
	{#if keyboard}
		<form class="flex gap-2 pb-1" onsubmit={submit}>
			<input bind:this={input} bind:value={text} aria-label="Text for remote device" placeholder="Type remote text" autocomplete="off" class="min-w-0 flex-1 rounded border px-2" />
			<button type="submit">{text ? 'Send' : 'Enter'}</button>
			<button type="button" aria-label="Remote backspace" onclick={() => send({kind:'key', action:'key', key:'BackSpace'})}>⌫</button>
		</form>
	{/if}
</div>
<style>
	.pad, .touch-tools { display: none; }
	@media (pointer: coarse), (max-width: 59.999rem) {
		.pad.enabled, .touch-tools { display: block; }
		.touch-tools button { min-height: 44px; padding-inline: .5rem; }
		.touch-tools button:disabled { opacity: .45; }
		.touch-tools button[aria-pressed=true] { color: var(--primary); }
	}
</style>
