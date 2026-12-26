export type BgTaskKind = 'cast' | 'audio' | 'media' | 'task';

export interface BgTask {
	id: string;
	kind: BgTaskKind;
	label: string;
	progress?: number;
	paused?: boolean;
	onPause?: () => void;
	onStop?: () => void;
}

class BgTaskManager {
	items = $state<BgTask[]>([]);

	upsert(task: BgTask) {
		const idx = this.items.findIndex((t) => t.id === task.id);
		if (idx >= 0) {
			const next = [...this.items];
			next[idx] = task;
			this.items = next;
		} else {
			this.items = [...this.items, task];
		}
	}

	remove(id: string) {
		this.items = this.items.filter((t) => t.id !== id);
	}

	stopAll() {
		for (const t of [...this.items]) {
			try {
				t.onStop?.();
			} catch {
				// ignore
			}
		}
		this.items = [];
	}
}

export const bgTasks = new BgTaskManager();
