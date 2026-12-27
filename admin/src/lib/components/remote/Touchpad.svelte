<script lang="ts">
	import { onDestroy, type Snippet } from 'svelte';
	import { MousePointer2, ZoomIn, ZoomOut } from 'lucide-svelte';

	const MIN_ZOOM = 1;
	const MAX_ZOOM = 4;
	const SENTINEL = '\u200b';
	const TAP_MOVE_PX = 10;
	const TAP_MAX_MS = 400;

	let {
		canvas,
		enabled,
		zoom = $bindable(1),
		send,
		children
	}: {
		canvas: HTMLCanvasElement | null;
		enabled: boolean;
		zoom?: number;
		send: (frame: Record<string, unknown>) => void;
		children: Snippet;
	} = $props();

	let surface: HTMLDivElement;
	let input = $state<HTMLInputElement>();
	let keyboard = $state(false);
	let drag = $state(false);
	let composing = false;
	let x = $state(0.5);
	let y = $state(0.5);
	let left = $state(0);
	let top = $state(0);
	let width = $state(0);
	let height = $state(0);

	// Pointer tracking for 1-finger touchpad and 2-finger pinch-to-zoom/pan.
	const pointers = new Map<number, { x: number; y: number }>();
	let singleId: number | null = null;
	let downX = 0;
	let downY = 0;
	let downAt = 0;
	let moved = false;
	let previousX = 0;
	let previousY = 0;
	let distance = 0;
	let pinchDist = 0;
	let pinchZoom = 1;
	let pinchMidX = 0;
	let pinchMidY = 0;
	let clickTimer: ReturnType<typeof setTimeout> | null = null;

	$effect(() => {
		const el = canvas;
		if (!el || !surface) return;
		const measure = () => {
			const rect = el.getBoundingClientRect();
			const area = surface.getBoundingClientRect();
			left = rect.left - area.left;
			top = rect.top - area.top;
			width = rect.width;
			height = rect.height;
		};
		const observer = new ResizeObserver(measure);
		observer.observe(el);
		observer.observe(surface);
		const viewport = el.closest<HTMLElement>('[data-screen-viewport]');
		viewport?.addEventListener('scroll', measure);
		return () => {
			observer.disconnect();
			viewport?.removeEventListener('scroll', measure);
		};
	});

	function clampZoom(v: number) {
		return Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, Math.round(v * 100) / 100));
	}

	function setZoomAround(nextZoom: number, clientX?: number, clientY?: number) {
		const target = clampZoom(nextZoom);
		const viewport = canvas?.closest<HTMLElement>('[data-screen-viewport]');
		if (!viewport || target === zoom) {
			zoom = target;
			return;
		}
		const rect = viewport.getBoundingClientRect();
		const focalX = clientX !== undefined ? clientX - rect.left : rect.width / 2;
		const focalY = clientY !== undefined ? clientY - rect.top : rect.height / 2;
		const ratio = target / zoom;
		const nextScrollLeft = (viewport.scrollLeft + focalX) * ratio - focalX;
		const nextScrollTop = (viewport.scrollTop + focalY) * ratio - focalY;
		zoom = target;
		requestAnimationFrame(() => {
			viewport.scrollLeft = Math.max(0, nextScrollLeft);
			viewport.scrollTop = Math.max(0, nextScrollTop);
		});
	}

	function mouse(action: string, button = 'left') {
		send({ kind: 'mouse', action, button, x, y });
	}
	function click(button: string) {
		mouse('move', button);
		mouse('down', button);
		if (clickTimer) clearTimeout(clickTimer);
		clickTimer = setTimeout(() => {
			clickTimer = null;
			mouse('up', button);
		}, 25);
	}
	function endDrag() {
		if (drag) mouse('up');
		drag = false;
	}
	function sendKey(key: string) {
		send({ kind: 'key', action: 'key', key });
	}
	function sendText(text: string) {
		if (!text) return;
		send({ kind: 'key', action: 'char', text });
	}
	function resetSentinel() {
		if (input) {
			input.value = SENTINEL;
			try {
				input.setSelectionRange(1, 1);
			} catch {
				// ignore if not focused
			}
		}
	}
	function reset() {
		if (clickTimer) {
			clearTimeout(clickTimer);
			clickTimer = null;
		}
		endDrag();
		pointers.clear();
		singleId = null;
		moved = false;
		pinchDist = 0;
		composing = false;
		keyboard = false;
		if (input) input.blur();
	}
	onDestroy(reset);
	$effect(() => {
		if (!enabled) reset();
	});

	function beginPinch() {
		const pts = Array.from(pointers.values());
		if (pts.length < 2) return;
		singleId = null;
		pinchDist = Math.max(1, Math.hypot(pts[1].x - pts[0].x, pts[1].y - pts[0].y));
		pinchZoom = zoom;
		pinchMidX = (pts[0].x + pts[1].x) / 2;
		pinchMidY = (pts[0].y + pts[1].y) / 2;
	}

	function start(e: PointerEvent) {
		if (!enabled) return;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
		pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
		if (pointers.size === 1) {
			singleId = e.pointerId;
			downX = e.clientX;
			downY = e.clientY;
			downAt = performance.now();
			moved = false;
			previousX = e.clientX;
			previousY = e.clientY;
			distance = 0;
			pinchDist = 0;
		} else if (pointers.size === 2) {
			beginPinch();
		}
	}

	function move(e: PointerEvent) {
		if (!enabled || !pointers.has(e.pointerId)) return;
		pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });

		if (pointers.size >= 2) {
			const pts = Array.from(pointers.values());
			const curDist = Math.max(1, Math.hypot(pts[1].x - pts[0].x, pts[1].y - pts[0].y));
			const curMidX = (pts[0].x + pts[1].x) / 2;
			const curMidY = (pts[0].y + pts[1].y) / 2;
			if (pinchDist > 0) {
				const viewport = canvas?.closest<HTMLElement>('[data-screen-viewport]');
				if (viewport) {
					viewport.scrollLeft -= curMidX - pinchMidX;
					viewport.scrollTop -= curMidY - pinchMidY;
				}
				setZoomAround(pinchZoom * (curDist / pinchDist), curMidX, curMidY);
			}
			pinchMidX = curMidX;
			pinchMidY = curMidY;
			return;
		}

		if (singleId !== e.pointerId) return;
		if (!moved) {
			const drift = Math.hypot(e.clientX - downX, e.clientY - downY);
			if (drift < TAP_MOVE_PX) return;
			moved = true;
			previousX = e.clientX;
			previousY = e.clientY;
			distance = drift;
			return;
		}
		const dx = e.clientX - previousX;
		const dy = e.clientY - previousY;
		previousX = e.clientX;
		previousY = e.clientY;
		distance += Math.hypot(dx, dy);
		x = Math.max(0, Math.min(1, x + dx / Math.max(1, width)));
		y = Math.max(0, Math.min(1, y + dy / Math.max(1, height)));
		const viewport = canvas?.closest<HTMLElement>('[data-screen-viewport]');
		if (viewport && canvas) {
			const rect = canvas.getBoundingClientRect();
			const view = viewport.getBoundingClientRect();
			const px = rect.left + x * rect.width;
			const py = rect.top + y * rect.height;
			viewport.scrollBy(
				px - Math.max(view.left + 12, Math.min(view.right - 12, px)),
				py - Math.max(view.top + 12, Math.min(view.bottom - 12, py))
			);
		}
		mouse('move');
	}

	function finish(e: PointerEvent) {
		if (!pointers.has(e.pointerId)) return;
		pointers.delete(e.pointerId);
		if (pointers.size === 1) {
			const [remainId, pt] = pointers.entries().next().value as [number, { x: number; y: number }];
			singleId = remainId;
			previousX = pt.x;
			previousY = pt.y;
			distance = 100; // prevent tap-click right after releasing a pinch finger
			pinchDist = 0;
			return;
		}
		if (singleId === e.pointerId) {
			singleId = null;
			const quickTap = !moved && performance.now() - downAt <= TAP_MAX_MS;
			if (enabled && quickTap && !drag && e.type === 'pointerup') {
				click('left');
			}
			if (e.type !== 'pointerup') endDrag();
		}
		pinchDist = 0;
	}

	function toggleKeyboard() {
		if (!enabled) return;
		if (keyboard && document.activeElement === input) {
			keyboard = false;
			input?.blur();
			return;
		}
		keyboard = true;
		resetSentinel();
		// Synchronous focus inside the click handler is required so iOS/Android opens the soft keyboard.
		input?.focus({ preventScroll: true });
	}

	function onInput(e: Event) {
		if (!enabled || composing) return;
		const ev = e as InputEvent;
		const el = e.currentTarget as HTMLInputElement;
		const val = el.value;

		if (ev.inputType === 'deleteContentBackward') {
			sendKey('BackSpace');
			resetSentinel();
			return;
		}
		if (ev.inputType === 'insertLineBreak' || ev.inputType === 'insertParagraph') {
			sendKey('Return');
			resetSentinel();
			return;
		}
		const typed = val.replaceAll(SENTINEL, '');
		if (typed) {
			sendText(typed);
		} else if (ev.data) {
			sendText(ev.data);
		}
		resetSentinel();
	}

	function onCompositionStart() {
		composing = true;
	}

	function onCompositionEnd(e: CompositionEvent) {
		composing = false;
		if (enabled && e.data) {
			sendText(e.data);
		}
		resetSentinel();
	}

	function onKeyDown(e: KeyboardEvent) {
		if (!enabled || composing) return;
		switch (e.key) {
			case 'Enter':
				e.preventDefault();
				sendKey('Return');
				resetSentinel();
				break;
			case 'Backspace':
				e.preventDefault();
				sendKey('BackSpace');
				resetSentinel();
				break;
			case 'Tab':
				e.preventDefault();
				sendKey('Tab');
				break;
			case 'Escape':
				e.preventDefault();
				sendKey('Escape');
				break;
			case 'ArrowUp':
				e.preventDefault();
				sendKey('Up');
				break;
			case 'ArrowDown':
				e.preventDefault();
				sendKey('Down');
				break;
			case 'ArrowLeft':
				e.preventDefault();
				sendKey('Left');
				break;
			case 'ArrowRight':
				e.preventDefault();
				sendKey('Right');
				break;
		}
	}

	function onInputBlur() {
		composing = false;
		keyboard = false;
	}
</script>

<svelte:window onblur={reset} />
<svelte:document
	onvisibilitychange={() => {
		if (document.hidden) reset();
	}}
/>

<div class="relative flex min-h-0 flex-1 overflow-hidden">
	{@render children()}
	<div
		bind:this={surface}
		class={['pad absolute inset-0 touch-none select-none', { enabled }]}
		role="application"
		aria-label="Remote touchpad. Slide to move, tap to click, pinch with two fingers to zoom."
		onpointerdown={start}
		onpointermove={move}
		onpointerup={finish}
		onpointercancel={finish}
		onlostpointercapture={finish}
		oncontextmenu={(e) => e.preventDefault()}
	>
		{#if enabled}
			<span
				class="absolute pointer-events-none text-white drop-shadow-md"
				style:left={left + x * width + 'px'}
				style:top={top + y * height + 'px'}
				style:transform="translate(-3px, -2px)"
			>
				<MousePointer2 size={20} fill="black" />
			</span>
		{/if}
	</div>
	<!-- Hidden live input so the phone keyboard sends every keypress immediately without a Send button -->
	<input
		bind:this={input}
		type="text"
		aria-label="Direct keyboard input for remote device"
		class="sr-only"
		autocomplete="off"
		autocorrect="off"
		autocapitalize="off"
		spellcheck={false}
		oninput={onInput}
		oncompositionstart={onCompositionStart}
		oncompositionend={onCompositionEnd}
		onkeydown={onKeyDown}
		onblur={onInputBlur}
	/>
</div>

<div class="touch-tools border-t border-border bg-surface px-2">
	<div class="flex items-center gap-1.5 overflow-x-auto whitespace-nowrap">
		<button
			disabled={!enabled}
			aria-pressed={drag}
			onclick={() => {
				if (drag) endDrag();
				else {
					mouse('down');
					drag = true;
				}
			}}
		>
			{drag ? 'Release' : 'Drag'}
		</button>
		<button disabled={!enabled || drag} onclick={() => click('right')}>Right click</button>
		<button disabled={!enabled} aria-pressed={keyboard} onclick={toggleKeyboard}>Keyboard</button>
		<button disabled={!enabled} onclick={() => send({ kind: 'scroll', x, y, dx: 0, dy: 1 })}>Scroll ↑</button>
		<button disabled={!enabled} onclick={() => send({ kind: 'scroll', x, y, dx: 0, dy: -1 })}>Scroll ↓</button>
		<span class="h-5 w-px bg-border shrink-0 mx-0.5"></span>
		<button
			disabled={zoom <= MIN_ZOOM}
			aria-label="Zoom out"
			onclick={() => setZoomAround(zoom - 0.5)}
		>
			<ZoomOut size={16} />
		</button>
		<button
			disabled={zoom <= MIN_ZOOM}
			aria-label="Reset zoom"
			onclick={() => setZoomAround(1)}
		>
			{Math.round(zoom * 100)}%
		</button>
		<button
			disabled={zoom >= MAX_ZOOM}
			aria-label="Zoom in"
			onclick={() => setZoomAround(zoom + 0.5)}
		>
			<ZoomIn size={16} />
		</button>
	</div>
	{#if keyboard}
		<div class="flex items-center gap-1.5 overflow-x-auto whitespace-nowrap border-t border-border/60 py-1">
			{#each [
				['Esc', 'Escape'],
				['Tab', 'Tab'],
				['Enter', 'Return'],
				['⌫', 'BackSpace'],
				['←', 'Left'],
				['↑', 'Up'],
				['↓', 'Down'],
				['→', 'Right']
			] as [label, key]}
				<button
					type="button"
					onpointerdown={(e) => e.preventDefault()}
					onclick={() => {
						sendKey(key);
						input?.focus({ preventScroll: true });
					}}
				>
					{label}
				</button>
			{/each}
		</div>
	{/if}
</div>

<style>
	.pad,
	.touch-tools {
		display: none;
	}
	@media (pointer: coarse), (max-width: 59.999rem) {
		.pad.enabled,
		.touch-tools {
			display: block;
		}
		.touch-tools button {
			min-height: 40px;
			padding-inline: 0.5rem;
			display: inline-flex;
			align-items: center;
			justify-content: center;
			gap: 0.25rem;
			font-size: 0.75rem;
		}
		.touch-tools button:disabled {
			opacity: 0.45;
		}
		.touch-tools button[aria-pressed='true'] {
			color: var(--primary);
			font-weight: 600;
		}
	}
</style>
