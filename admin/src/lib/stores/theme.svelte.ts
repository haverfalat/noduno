type ThemeMode = 'dark' | 'light' | 'system';

class ThemeStore {
	mode = $state<ThemeMode>('dark');

	constructor() {
		if (typeof window !== 'undefined') {
			const saved = localStorage.getItem('noduno.theme') as ThemeMode | null;
			if (saved === 'dark' || saved === 'light' || saved === 'system') {
				this.mode = saved;
			}
			this.apply();
		}
	}

	set(m: ThemeMode) {
		this.mode = m;
		if (typeof window !== 'undefined') {
			localStorage.setItem('noduno.theme', m);
			this.apply();
		}
	}

	apply() {
		if (typeof document === 'undefined') return;
		const dark =
			this.mode === 'dark' ||
			(this.mode === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches);
		document.documentElement.classList.toggle('dark', dark);
	}
}

export const themeStore = new ThemeStore();
