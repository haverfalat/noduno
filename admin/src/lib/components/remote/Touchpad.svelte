<script lang="ts">
	import { onDestroy, type Snippet } from 'svelte';
	import { Keyboard, MousePointer2 } from 'lucide-svelte';
	import { isMobileTouchDevice } from '$utils/windows';

	const MIN_ZOOM = 1;
	const MAX_ZOOM = 4;
	const SENTINEL = '\u200b';
	const TAP_MOVE_PX = 10;
	const TAP_MAX_MS = 320;
	const DOUBLE_TAP_MS = 280;
	const TWO_FINGER_TAP_PX = 16;
	const PINCH_LOCK_RATIO = 0.12;
	const SCROLL_STEP_PX = 24;

	let {
		canvas,
		enabled,
		zoom = $bindable(1),
		panX = $bindable(0),
		panY = $bindable(0),
		send,
		children
	}: {
		canvas: HTMLCanvasElement | null;
		enabled: boolean;
		zoom?: number;
		panX?: number;
		panY?: number;
		send: (frame: Record<string, unknown>) => void;
		children: Snippet;
	} = $props();

	let surface = $state<HTMLDivElement>();
	let input = $state<HTMLInputElement>();
	let touchActive = $state(isMobileTouchDevice());
	let keyboard = $state(false);
	let drag = $state(false);
	let composing = false;
	let x = $state(0.5);
	let y = $state(0.5);
	let left = $state(0);
	let top = $state(0);
	let width = $state(0);
	let height = $state(0);

	// Pointer tracking for 1-finger cursor/tap/double-tap-drag and 2-finger tap/scroll/pinch.
	const pointers = new Map<number, { x: number; y: number }>();
	let singleId: number | null = null;
	let downX = 0;
	let downY = 0;
	let downAt = 0;
	let moved = false;
	let previousX = 0;
	let previousY = 0;
	let lastTapAt = 0;
	let secondTapCandidate = false;
	let suppressTap = false;

	let twoStartAt = 0;
	let twoStartDist = 0;
	let twoStartMidX = 0;
	let twoStartMidY = 0;
	let twoMidX = 0;
	let twoMidY = 0;
	let twoMode: 'none' | 'scroll' | 'pinch' = 'none';
	let pinchBaseZoom = 1;
	let pinchBasePanX = 0;
	let pinchBasePanY = 0;
	let scrollAccX = 0;
	let scrollAccY = 0;
	let clickTimer: ReturnType<typeof setTimeout> | null = null;

	function measureCanvas() {
		if (!canvas || !surface) return;
		const rect = canvas.getBoundingClientRect();
		const area = surface.getBoundingClientRect();
		left = rect.left - area.left;
		top = rect.top - area.top;
		width = rect.width;
		height = rect.height;
	}

	$effect(() => {
		const el = canvas;
		const surf = surface;
		if (!el || !surf) return;
		measureCanvas();
		const observer = new ResizeObserver(measureCanvas);
		observer.observe(el);
		observer.observe(surf);
		return () => observer.disconnect();
	});

	$effect(() => {
		void zoom;
		void panX;
		void panY;
		if (zoom <= MIN_ZOOM && (panX !== 0 || panY !== 0)) {
			panX = 0;
			panY = 0;
		}
		requestAnimationFrame(measureCanvas);
	});

	function clampZoom(v: number) {
		return Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, Math.round(v * 1000) / 1000));
	}

	function clampPan(nx: number, ny: number, z: number) {
		const viewport = canvas?.closest<HTMLElement>('[data-screen-viewport]');
		if (!viewport || z <= MIN_ZOOM) return { x: 0, y: 0 };
		const vw = viewport.clientWidth;
		const vh = viewport.clientHeight;
		return {
			x: Math.max(vw - vw * z, Math.min(0, nx)),
			y: Math.max(vh - vh * z, Math.min(0, ny))
		};
	}

	function resetZoom() {
		zoom = 1;
		panX = 0;
		panY = 0;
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
		if (drag) mouse('up', 'left');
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
		secondTapCandidate = false;
		suppressTap = false;
		twoMode = 'none';
		scrollAccX = 0;
		scrollAccY = 0;
		composing = false;
		keyboard = false;
		if (input) input.blur();
	}
	onDestroy(reset);
	$effect(() => {
		if (!enabled) reset();
	});

	function beginTwoFinger() {
		const pts = Array.from(pointers.values());
		if (pts.length < 2) return;
		endDrag();
		singleId = null;
		secondTapCandidate = false;
		suppressTap = true;
		twoStartAt = performance.now();
		twoStartDist = Math.max(1, Math.hypot(pts[1].x - pts[0].x, pts[1].y - pts[0].y));
		twoStartMidX = (pts[0].x + pts[1].x) / 2;
		twoStartMidY = (pts[0].y + pts[1].y) / 2;
		twoMidX = twoStartMidX;
		twoMidY = twoStartMidY;
		twoMode = 'none';
		pinchBaseZoom = zoom;
		pinchBasePanX = panX;
		pinchBasePanY = panY;
		scrollAccX = 0;
		scrollAccY = 0;
	}

	function start(e: PointerEvent) {
		if (!enabled) return;
		(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
		pointers.set(e.pointerId, { x: e.clientX, y: e.clientY });
		if (pointers.size === 1) {
			const now = performance.now();
			singleId = e.pointerId;
			downX = e.clientX;
			downY = e.clientY;
			downAt = now;
			moved = false;
			suppressTap = false;
			secondTapCandidate = now - lastTapAt <= DOUBLE_TAP_MS;
			previousX = e.clientX;
			previousY = e.clientY;
		} else if (pointers.size === 2) {
			beginTwoFinger();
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
			const mdx = curMidX - twoMidX;
			const mdy = curMidY - twoMidY;
			twoMidX = curMidX;
			twoMidY = curMidY;

			if (twoMode === 'none') {
				const ratioDelta = Math.abs(curDist - twoStartDist) / twoStartDist;
				const midMove = Math.hypot(curMidX - twoStartMidX, curMidY - twoStartMidY);
				if (ratioDelta >= PINCH_LOCK_RATIO) {
					twoMode = 'pinch';
				} else if (midMove >= TWO_FINGER_TAP_PX) {
					twoMode = 'scroll';
				}
			}

			if (twoMode === 'pinch') {
				const viewport = canvas?.closest<HTMLElement>('[data-screen-viewport]');
				if (viewport) {
					const vRect = viewport.getBoundingClientRect();
					const nextZ = clampZoom(pinchBaseZoom * (curDist / twoStartDist));
					const contentX = (twoStartMidX - vRect.left - pinchBasePanX) / pinchBaseZoom;
					const contentY = (twoStartMidY - vRect.top - pinchBasePanY) / pinchBaseZoom;
					const rawPanX = curMidX - vRect.left - contentX * nextZ;
					const rawPanY = curMidY - vRect.top - contentY * nextZ;
					const clamped = clampPan(rawPanX, rawPanY, nextZ);
					zoom = nextZ;
					panX = clamped.x;
					panY = clamped.y;
				}
			} else if (twoMode === 'scroll') {
				scrollAccX += mdx;
				scrollAccY += mdy;
				const sx = Math.trunc(scrollAccX / SCROLL_STEP_PX);
				const sy = Math.trunc(scrollAccY / SCROLL_STEP_PX);
				if (sx !== 0 || sy !== 0) {
					scrollAccX -= sx * SCROLL_STEP_PX;
					scrollAccY -= sy * SCROLL_STEP_PX;
					send({ kind: 'scroll', x, y, dx: -sx, dy: sy });
				}
			}
			return;
		}

		if (singleId !== e.pointerId) return;
		if (!moved) {
			const drift = Math.hypot(e.clientX - downX, e.clientY - downY);
			if (drift < TAP_MOVE_PX) return;
			moved = true;
			previousX = e.clientX;
			previousY = e.clientY;
			// Double-tap and drag to select text or drag windows, like a laptop trackpad.
			if (secondTapCandidate && !drag && !suppressTap) {
				mouse('move', 'left');
				mouse('down', 'left');
				drag = true;
			}
			return;
		}
		const dx = e.clientX - previousX;
		const dy = e.clientY - previousY;
		previousX = e.clientX;
		previousY = e.clientY;
		x = Math.max(0, Math.min(1, x + dx / Math.max(1, width)));
		y = Math.max(0, Math.min(1, y + dy / Math.max(1, height)));
		const viewport = canvas?.closest<HTMLElement>('[data-screen-viewport]');
		if (viewport && canvas && zoom > MIN_ZOOM) {
			const rect = canvas.getBoundingClientRect();
			const view = viewport.getBoundingClientRect();
			const px = rect.left + x * rect.width;
			const py = rect.top + y * rect.height;
			const overX = px - Math.max(view.left + 16, Math.min(view.right - 16, px));
			const overY = py - Math.max(view.top + 16, Math.min(view.bottom - 16, py));
			if (overX !== 0 || overY !== 0) {
				const clamped = clampPan(panX - overX, panY - overY, zoom);
				panX = clamped.x;
				panY = clamped.y;
			}
		}
		mouse('move');
	}

	function finish(e: PointerEvent) {
		if (!pointers.has(e.pointerId)) return;
		const hadTwo = pointers.size >= 2;
		pointers.delete(e.pointerId);

		if (hadTwo && pointers.size === 1) {
			const elapsed = performance.now() - twoStartAt;
			if (enabled && e.type === 'pointerup' && twoMode === 'none' && elapsed <= TAP_MAX_MS) {
				click('right');
			}
			const [remainId, pt] = pointers.entries().next().value as [number, { x: number; y: number }];
			singleId = remainId;
			previousX = pt.x;
			previousY = pt.y;
			moved = true;
			suppressTap = true;
			twoMode = 'none';
			return;
		}

		if (singleId === e.pointerId) {
			singleId = null;
			const now = performance.now();
			if (drag) {
				endDrag();
				lastTapAt = 0;
			} else if (enabled && e.type === 'pointerup' && !moved && !suppressTap && now - downAt <= TAP_MAX_MS) {
				click('left');
				lastTapAt = secondTapCandidate ? 0 : now;
			}
			secondTapCandidate = false;
			suppressTap = false;
			if (e.type !== 'pointerup') endDrag();
		}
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
	{#if touchActive}
		<div
			bind:this={surface}
			class={['pad absolute inset-0 touch-none select-none', { enabled }]}
			role="application"
			aria-label="Remote trackpad. Slide to move, tap to click, double-tap and slide to drag, two-finger tap to right click, two-finger slide to scroll, pinch to zoom."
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
	{/if}
</div>

{#if touchActive}
	<div class="touch-tools border-t border-border bg-surface px-2">
	<div class="flex items-center justify-between gap-2">
		<button type="button" disabled={!enabled} aria-pressed={keyboard} onclick={toggleKeyboard}>
			<Keyboard size={16} />
			<span>Keyboard</span>
		</button>
		{#if drag}
			<span class="text-[11px] font-medium text-primary">Dragging</span>
		{:else if zoom > MIN_ZOOM}
			<button type="button" class="text-xs text-muted-foreground tabular-nums" onclick={resetZoom}>
				{Math.round(zoom * 100)}% (reset)
			</button>
		{/if}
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
{/if}

<style>
	.pad {
		display: none;
	}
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
		gap: 0.35rem;
		font-size: 0.75rem;
	}
	.touch-tools button:disabled {
		opacity: 0.45;
	}
	.touch-tools button[aria-pressed='true'] {
		color: var(--primary);
		font-weight: 600;
	}
</style>
