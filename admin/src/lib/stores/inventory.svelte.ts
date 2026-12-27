import { devicesApi } from '$api/endpoints';
import type { Device, Group } from '$api/types';
import { auth } from './auth.svelte';

class InventoryStore {
	groups = $state<Group[]>([]);
	devices = $state<Device[]>([]);
	grants = $state<{ Username: string; Group: string; Role: string }[]>([]);
	loading = $state(false);
	live = $state(false);
	version = $state(0);
	error = $state('');
	lastUpdated = $state('');
	private watching = false;
	private inflight = false;
	private fallbackTimer: ReturnType<typeof setInterval> | null = null;

	async refresh(silent = false) {
		if (!auth.authenticated || this.inflight) return;
		this.inflight = true;
		if (!silent && this.devices.length === 0) this.loading = true;
		this.error = '';
		try {
			const inv = await devicesApi.inventory();
			this.groups = inv.Groups ?? [];
			this.devices = inv.Devices ?? [];
			this.grants = inv.Grants ?? [];
			this.lastUpdated = new Date().toLocaleTimeString();
		} catch (err) {
			this.error = err instanceof Error ? err.message : String(err);
		} finally {
			this.loading = false;
			this.inflight = false;
		}
	}

	startWatch() {
		if (this.watching) return;
		this.watching = true;
		void this.loop();
		if (!this.fallbackTimer) {
			this.fallbackTimer = setInterval(() => {
				if (this.watching && !this.live && auth.authenticated && document.visibilityState === 'visible') {
					void this.refresh(true);
				}
			}, 5000);
		}
	}

	stopWatch() {
		this.watching = false;
		this.live = false;
		if (this.fallbackTimer) {
			clearInterval(this.fallbackTimer);
			this.fallbackTimer = null;
		}
	}

	private async loop() {
		while (this.watching && auth.authenticated) {
			try {
				const next = await devicesApi.changes(this.version);
				this.live = true;
				if (typeof next === 'number' && !Number.isNaN(next) && next !== this.version) {
					this.version = next;
					await this.refresh(true);
				}
			} catch {
				this.live = false;
				await new Promise((r) => setTimeout(r, 2000));
			}
		}
		this.watching = false;
		this.live = false;
	}
}

export const inventory = new InventoryStore();
