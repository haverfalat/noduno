export type BgTaskKind = 'cast' | 'audio' | 'media' | 'task';

export interface Playback {
	devices: number[];
	bulk: boolean;
	position: number;
	duration: number;
	volume: number;
	muted: boolean;
}

export type Adjustment = { volume: number } | { muted: boolean } | { seek_sec: number };

interface Task {
	media?: Playback;
	onAdjust?: (change: Adjustment) => void;
	kind: BgTaskKind;
	label: string;
	progress?: number;
	paused?: boolean;
	onPause?: () => void;
	onStop?: () => void;
}

type Row = Task & { id: string; startedAt: number };
type Summary = Omit<Row, 'onPause' | 'onStop' | 'onAdjust'> & { pausable: boolean; stoppable: boolean };
type Message =
	| { type: 'hello' }
	| { type: 'adjust'; id: string; change: Adjustment }
	| { type: 'snapshot'; owner: string; tasks: Summary[] }
	| { type: 'pause' | 'stop'; id: string };

export class BgTaskManager {
	items = $state.raw<Row[]>([]);
	private local = new Map<string, Row>();
	private peers = new Map<string, { seen: number; rows: Row[] }>();
	private channel?: BroadcastChannel;
	private owner = '';
	private seq = 0;

	begin(task: Task) {
		const id = this.owner + ':' + ++this.seq;
		this.local.set(id, { ...task, id, startedAt: Date.now() });
		this.publish();
		const local = this.local;
		return {
			get active() { return local.has(id); },
			update: (changes: Partial<Task>) => {
				const row = local.get(id);
				if (!row) return;
				local.set(id, { ...row, ...changes });
				this.publish();
			},
			finish: () => {
				if (local.delete(id)) this.publish();
			}
		};
	}

	private refresh() {
		this.items = [...this.local.values(), ...Array.from(this.peers.values()).flatMap(p => p.rows)]
			.sort((a, b) => a.startedAt - b.startedAt || a.id.localeCompare(b.id));
	}

	private send(message: Message) {
		this.channel?.postMessage(message);
	}

	private publish() {
		this.refresh();
		const tasks = Array.from(this.local.values(), ({ id, startedAt, kind, label, progress, paused, media, onPause, onStop }) =>
			({ id, startedAt, kind, label, progress, paused, media, pausable: !!onPause, stoppable: !!onStop }));
		this.send({ type: 'snapshot', owner: this.owner, tasks });
	}

	private receive(msg: Message) {
		if (msg.type === 'adjust') {
			this.local.get(msg.id)?.onAdjust?.(msg.change);
		} else if (msg.type === 'hello') {
			if (this.local.size) this.publish();
		} else if (msg.type === 'snapshot') {
			const rows = msg.tasks.map(({ pausable, stoppable, ...task }) => ({
				...task,
				onAdjust: task.media ? (change: Adjustment) => this.send({ type: 'adjust', id: task.id, change }) : undefined,
				onPause: pausable ? () => this.send({ type: 'pause', id: task.id }) : undefined,
				onStop: stoppable ? () => this.send({ type: 'stop', id: task.id }) : undefined
			}));
			if (rows.length) this.peers.set(msg.owner, { seen: Date.now(), rows });
			else this.peers.delete(msg.owner);
			this.refresh();
		} else {
			const task = this.local.get(msg.id);
			if (msg.type === 'pause') task?.onPause?.();
			if (msg.type === 'stop') task?.onStop?.();
		}
	}

	stopAll() {
		const tasks = [...this.local.values()];
		this.local.clear();
		for (const task of tasks) {
			try { task.onStop?.(); } catch { /* Continue releasing other sessions. */ }
		}
		this.publish();
	}

	connect(scope: string) {
		this.owner = crypto.getRandomValues(new Uint32Array(4)).join('-');
		if (typeof BroadcastChannel !== 'undefined') {
			this.channel = new BroadcastChannel('noduno.tasks.' + scope);
			this.channel.onmessage = (e: MessageEvent<Message>) => this.receive(e.data);
		}
		const sync = () => {
			this.send({ type: 'hello' });
			if (this.local.size) this.publish();
		};
		const leave = () => this.stopAll();
		const tick = setInterval(() => {
			for (const [owner, peer] of this.peers) {
				if (Date.now() - peer.seen > 90000) {
					this.peers.delete(owner);
					this.refresh();
				}
			}
			if (this.local.size) this.publish();
		}, 15000);
		window.addEventListener('pageshow', sync);
		window.addEventListener('focus', sync);
		window.addEventListener('pagehide', leave);
		sync();
		return () => {
			window.removeEventListener('pageshow', sync);
			window.removeEventListener('focus', sync);
			window.removeEventListener('pagehide', leave);
			clearInterval(tick);
			this.peers.clear();
			this.stopAll();
			this.channel?.close();
			this.channel = undefined;
		};
	}
}

export const bgTasks = new BgTaskManager();

export async function trackBatch(label: string, actions: Promise<unknown>[]) {
	if (!actions.length) return;
	const task = bgTasks.begin({ kind: 'task', label, progress: 0 });
	let done = 0;
	try {
		await Promise.allSettled(actions.map(action => action.finally(() => {
			task.update({ progress: ++done / actions.length });
		})));
	} finally {
		task.finish();
	}
}
