import { goto } from '$app/navigation';
import { base } from '$app/paths';

export function isTauriDesktop(): boolean {
	return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window;
}

export function isMobileTouchDevice(): boolean {
	if (typeof window === 'undefined' || isTauriDesktop()) return false;
	return (
		window.matchMedia('(pointer: coarse)').matches ||
		(window.matchMedia('(hover: none)').matches && (navigator.maxTouchPoints ?? 0) > 0)
	);
}

interface TauriInternals {
	invoke?: <T = unknown>(cmd: string, args?: Record<string, unknown>) => Promise<T>;
	transformCallback?: (cb: (payload: unknown) => void, once?: boolean) => number;
}

export function tauriInvoke<T>(cmd: string, args?: Record<string, unknown>): Promise<T> {
	const internals = (window as unknown as { __TAURI_INTERNALS__?: TauriInternals }).__TAURI_INTERNALS__;
	if (!internals?.invoke) {
		return Promise.reject(new Error('Desktop app required'));
	}
	return internals.invoke<T>(cmd, args);
}

export async function listenTauriEvent<T>(eventName: string, handler: (payload: T) => void): Promise<() => void> {
	const internals = (window as unknown as { __TAURI_INTERNALS__?: TauriInternals }).__TAURI_INTERNALS__;
	if (!internals?.invoke || !internals?.transformCallback) {
		return () => {};
	}
	const callbackId = internals.transformCallback((ev) => {
		const wrapped = ev as { payload?: T };
		if (wrapped && 'payload' in wrapped && wrapped.payload !== undefined) {
			handler(wrapped.payload);
		}
	});
	const eventId = await internals.invoke<number>('plugin:event|listen', {
		event: eventName,
		target: { kind: 'Any' },
		handler: callbackId
	});
	return () => {
		void internals.invoke?.('plugin:event|unlisten', { event: eventName, eventId }).catch(() => {});
	};
}

export async function openDeviceWindow(deviceId: number, host: string, tab?: string, newWindow = false) {
	const qs = tab ? `?tab=${encodeURIComponent(tab)}` : '';
	const path = `${base}/devices/${deviceId}${qs}`;

	if (!newWindow) return goto(path);
	return openToolWindow(path, 'device-' + deviceId, host);
}

export function openAudioWindow(ids: number[]) {
	const path = base + '/audio?ids=' + ids.join(',');
	return openToolWindow(path, 'device-audio-' + Date.now(), 'Audio');
}

async function openToolWindow(path: string, label: string, title: string) {
	if (isMobileTouchDevice()) return goto(path);
	if (isTauriDesktop()) {
		try {
			await tauriInvoke('plugin:webview|create_webview_window', {
				options: {
					label, title: title + ' - Noduno', url: path,
					width: 1280, height: 800, maximized: true, resizable: true,
					backgroundColor: '#0f141d'
				}
			});
			return;
		} catch {
			// Fall back to the browser or current view.
		}
	}
	if (window.open(path, 'noduno-' + label, 'popup,width=1200,height=780')) return;
	await goto(path);
}
