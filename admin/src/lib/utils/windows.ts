import { goto } from '$app/navigation';
import { base } from '$app/paths';

export function isTauriDesktop(): boolean {
	return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window;
}

export async function openDeviceWindow(deviceId: number, host: string, tab?: string, newWindow = false) {
	const qs = tab ? `?tab=${encodeURIComponent(tab)}` : '';
	const path = `${base}/devices/${deviceId}${qs}`;

	if (window.matchMedia('(max-width: 59.999rem), (pointer: coarse)').matches) {
		await goto(path);
		return;
	}

	if (isTauriDesktop() && newWindow) {
		try {
			const invoke = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (cmd: string, args: unknown) => Promise<unknown> } })
				.__TAURI_INTERNALS__?.invoke;
			if (invoke) {
				await invoke('plugin:webview|create_webview_window', {
					options: {
						label: `device-${deviceId}`,
						title: `${host} - Noduno`,
						url: path,
						width: 1280,
						height: 800,
						maximized: true,
						resizable: true,
						backgroundColor: '#0f141d'
					}
				});
				return;
			}
		} catch {
			// fall back to window.open / navigation
		}
	}

	if (newWindow && typeof window !== 'undefined') {
		window.open(path, `noduno-device-${deviceId}`, 'popup,width=1200,height=780');
		return;
	}

	await goto(path);
}
