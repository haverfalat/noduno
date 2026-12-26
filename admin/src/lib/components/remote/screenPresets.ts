export interface ScreenPreset {
	name: string;
	fps: number;
	quality: number;
	scale: number;
	compression: 'jpeg' | 'png' | 'h264';
}

export const SCREEN_PRESETS: ScreenPreset[] = [
	{ name: 'Balanced', fps: 30, quality: 75, scale: 0.75, compression: 'jpeg' },
	{ name: 'H.264 60 FPS (HW)', fps: 60, quality: 75, scale: 1.0, compression: 'h264' },
	{ name: 'Ultra 60 FPS', fps: 60, quality: 60, scale: 0.75, compression: 'jpeg' },
	{ name: 'Crisp 60 FPS', fps: 60, quality: 85, scale: 1.0, compression: 'jpeg' },
	{ name: 'High quality', fps: 24, quality: 90, scale: 1.0, compression: 'jpeg' },
	{ name: 'Low bandwidth', fps: 10, quality: 45, scale: 0.5, compression: 'jpeg' },
	{ name: 'Maximum quality (PNG)', fps: 12, quality: 100, scale: 1.0, compression: 'png' }
];

export const FPS_OPTIONS = [5, 8, 10, 12, 15, 24, 30, 60];
export const QUALITY_OPTIONS = [40, 45, 60, 75, 85, 90, 100];
export const SCALE_OPTIONS = [
	{ label: 'Scale: 50%', value: 0.5 },
	{ label: 'Scale: 75%', value: 0.75 },
	{ label: 'Scale: 100%', value: 1.0 }
];
export const LAYOUT_OPTIONS = [
	{ label: 'Single display', value: 'single' },
	{ label: 'Side-by-side (All)', value: 'side_by_side' },
	{ label: 'Stacked (All)', value: 'stacked' },
	{ label: 'Grid (All)', value: 'grid' }
];

export const SHORTCUT_KEYS: { label: string; key: string; modifiers?: string[] }[] = [
	{ label: 'Win / Super', key: 'LeftSuper' },
	{ label: 'Win + R (Run)', key: 'R', modifiers: ['super'] },
	{ label: 'Win + E (Explorer)', key: 'E', modifiers: ['super'] },
	{ label: 'Win + D (Desktop)', key: 'D', modifiers: ['super'] },
	{ label: 'Alt + Tab', key: 'Tab', modifiers: ['alt'] },
	{ label: 'Ctrl + Shift + Esc', key: 'Escape', modifiers: ['ctrl', 'shift'] },
	{ label: 'Ctrl + Alt + Del', key: 'Delete', modifiers: ['ctrl', 'alt'] }
];

const BROWSER_KEY_MAP: Record<string, string> = {
	Enter: 'Return',
	Backspace: 'BackSpace',
	Tab: 'Tab',
	Escape: 'Escape',
	' ': 'Space',
	Delete: 'Delete',
	Insert: 'Insert',
	Home: 'Home',
	End: 'End',
	PageUp: 'PageUp',
	PageDown: 'PageDown',
	ArrowLeft: 'Left',
	ArrowUp: 'Up',
	ArrowRight: 'Right',
	ArrowDown: 'Down',
	CapsLock: 'CapsLock',
	PrintScreen: 'PrintScreen',
	Meta: 'LeftSuper',
	OS: 'LeftSuper',
	Shift: 'LeftShift',
	Control: 'LeftControl',
	Alt: 'LeftAlt'
};

export function mapBrowserKey(e: KeyboardEvent): { action: 'char' | 'key'; key?: string; text?: string; modifiers?: string[] } | null {
	const mods: string[] = [];
	if (e.ctrlKey) mods.push('ctrl');
	if (e.altKey) mods.push('alt');
	if (e.shiftKey) mods.push('shift');
	if (e.metaKey) mods.push('super');

	if (e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey) {
		return { action: 'char', text: e.key };
	}
	const mapped = BROWSER_KEY_MAP[e.key] ?? (/^F([1-9]|1[0-2])$/.test(e.key) ? e.key : e.key.length === 1 ? e.key : '');
	if (!mapped) return null;
	return { action: 'key', key: mapped, modifiers: mods };
}

export function formatDisplayLabel(idx: number, d: { name?: string; primary?: boolean; width?: number; height?: number }): string {
	let name = (d.name ?? '').trim();
	if (!name || name.startsWith('\\\\.\\DISPLAY')) {
		name = `Display ${idx + 1}`;
	}
	const dims = `${d.width ?? 0}x${d.height ?? 0}`;
	return d.primary ? `${name} (Primary, ${dims})` : `${name} (${dims})`;
}
