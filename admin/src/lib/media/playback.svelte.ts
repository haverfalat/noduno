import { openSession, type RemoteSession } from '$api/session';
import { mediaUploadName, uploadRemoteBytes } from '$api/files';
import { bgTasks, type Adjustment, type Playback } from '$stores/bgTasks.svelte';
import type { Device } from '$api/types';

interface Settings {
	kind: string;
	mode: string;
	title: string;
	loop: boolean;
	keep_open_at_end: boolean;
	volume: number;
	muted: boolean;
}

interface State {
	active: boolean;
	ready: boolean;
	playing: boolean;
	ended?: boolean;
	volume: number;
	muted: boolean;
	position_sec: number;
	duration_sec: number;
	error?: string;
}

export function mediaTask(id: number) {
	return bgTasks.items.find(t => t.media?.devices.includes(id));
}

function request(s: RemoteSession, op: string, args: object) {
	return new Promise<State>((resolve, reject) => {
		const id = crypto.getRandomValues(new Uint32Array(4)).join('-');
		const timer = setTimeout(() => fail('Player timeout'), 30000);
		const offClose = s.onClose(() => fail('Player disconnected'));
		const off = s.onMessage(msg => {
			if (msg.id !== id) return;
			const state = msg.media_state as State;
			if (msg.error || !state || state.error) return fail(String(msg.error || state?.error || 'No player response'));
			cleanup();
			resolve(state);
		});
		function cleanup() { clearTimeout(timer); offClose(); off(); }
		function fail(reason: string) { cleanup(); reject(new Error(reason)); }
		s.send({ id, op: 'media.' + op, media_req: args });
	});
}

export async function playMedia(devices: Device[], source: string | File, config: Settings) {
	if (!devices.length) throw new Error('No online devices selected');
	if (devices.some(d => mediaTask(d.ID))) throw new Error('Stop existing playback in the top bar first.');
	const controller = crypto.getRandomValues(new Uint32Array(4)).join('-');
	const abort = new AbortController();
	const sessions = new Map<number, RemoteSession>();
	const bulk = devices.length > 1;
	const target = bulk ? devices.length + ' devices' : devices[0].Host;
	const media: Playback = { devices: devices.map(d => d.ID), bulk, position: 0, duration: 0, volume: config.volume, muted: config.muted };
	let timer: ReturnType<typeof setTimeout>;
	let heartbeat: ReturnType<typeof setInterval> | undefined;
	let stopped = false;
	let started = false;
	let paused = false;
	let lastPos = 0;
	let lastDur = 0;
	let queue = Promise.resolve();
	const task = bgTasks.begin({ kind: 'media', label: 'Preparing ' + target, media, onStop: stop });

	function stop() {
		if (stopped) return;
		stopped = true;
		abort.abort();
		clearTimeout(timer);
		clearInterval(heartbeat);
		task.finish();
		for (const s of sessions.values()) {
			s.send({ op: 'media.stop', id: controller, media_req: { controller } });
			s.close();
		}
		sessions.clear();
	}

	async function call(d: Device, op: string, extra: object = {}) {
		abort.signal.throwIfAborted();
		try {
			const s = sessions.get(d.ID);
			if (!s) throw new Error('Player disconnected');
			return await request(s, op, { ...extra, controller });
		} catch (e) {
			throw new Error(d.Host + ': ' + (e instanceof Error ? e.message : String(e)));
		}
	}

	async function update(op: string, change?: Adjustment) {
		if (stopped) return;
		clearTimeout(timer);
		try {
			const states = await Promise.all(devices.map(d => call(d, op, change)));
			if (stopped) return;
			const state = states[0];
			if (states.some(s => !s.active)) {
				if (!started) throw new Error('A device closed the player before playback started.');
				return stop();
			}
			paused = states.every(s => !s.playing);
			if (state.duration_sec > 0) lastDur = state.duration_sec;
			if (change && 'seek_sec' in change) {
				lastPos = change.seek_sec;
			} else if (state.position_sec > 0) {
				lastPos = state.position_sec;
			} else if (state.ended && lastDur > 0) {
				lastPos = lastDur;
			}
			task.update({
				label: (state.ended ? 'Ended on ' : 'Media on ') + target,
				media: { ...media, position: lastPos, duration: lastDur, volume: state.volume, muted: state.muted },
				paused,
				onPause: () => enqueue(paused ? 'resume' : 'pause'),
				onAdjust: change => enqueue('volume' in change ? 'volume' : 'muted' in change ? 'mute' : 'seek', change)
			});
			timer = setTimeout(() => enqueue('status'), 1000);
		} catch (err) {
			if (!started) throw err;
			if (stopped) return;
			task.update({ label: err instanceof Error ? err.message : 'Playback failed' });
			timer = setTimeout(stop, 3500);
		}
	}

	function enqueue(op: string, change?: Adjustment) {
		queue = queue.then(() => update(op, change));
	}

	try {
		const file = typeof source === 'string' ? null : source;
		const src = file ? mediaUploadName(file.name) : source;
		const deadline = AbortSignal.timeout(30000);
		const connectSignal = AbortSignal.any([abort.signal, deadline]);
		const initial = await Promise.all(devices.map(async d => {
			let s: RemoteSession;
			try {
				s = await openSession(d.ID, 'sysmgmt', connectSignal);
			} catch (err) {
				throw new Error(d.Host + ': ' + (err instanceof Error ? err.message : 'Connection failed'));
			}
			if (stopped) { s.close(); throw new Error('Cancelled'); }
			sessions.set(d.ID, s);
			s.onClose(() => { sessions.delete(d.ID); });
			const state = await call(d, 'prepare', { ...config, source: src, media_upload: !!file, broadcast: bulk });
			if (!state.active) throw new Error(d.Host + ': player could not open this source.');
			return state;
		}));

		let checking = false;
		heartbeat = setInterval(async () => {
			if (checking || stopped) return;
			checking = true;
			try {
				await Promise.all(devices.map(d => call(d, 'status')));
			} catch {
				// The next upload or readiness check reports the failing device.
			} finally { checking = false; }
		}, 20000);

		if (file) {
			const sent = new Map<number, number>();
			let uploaded = 0;
			let last = 0;
			await Promise.all(devices.map(async d => {
				try {
					await uploadRemoteBytes(d.ID, String(src), file, bytes => {
						uploaded += bytes - (sent.get(d.ID) ?? 0);
						sent.set(d.ID, bytes);
						const now = performance.now();
						if (now - last < 100 && bytes < file.size) return;
						last = now;
						const progress = uploaded / (file.size * devices.length);
						task.update({ label: 'Uploading to ' + target + ' (' + Math.round(progress * 100) + '%)', progress });
					}, abort.signal);
				} catch (err) {
					throw new Error(d.Host + ': ' + (err instanceof Error ? err.message : 'Upload failed'));
				}
			}));
		}

		let ready = 0;
		const report = () => task.update({ label: 'Ready ' + ready + ' / ' + devices.length + ' for ' + target, progress: ready / devices.length });
		report();
		await Promise.all(devices.map(async (d, i) => {
			const until = Date.now() + 60000;
			let state = initial[i];
			while (!state.ready) {
				if (!state.active || Date.now() > until) throw new Error(d.Host + ': cannot load media. Check the source and codec.');
				await new Promise(resolve => setTimeout(resolve, 400));
				state = await call(d, 'status');
			}
			ready++;
			report();
		}));
		clearInterval(heartbeat);
		abort.signal.throwIfAborted();
		await update('resume');
		started = true;
	} catch (err) {
		const cancelled = stopped;
		stop();
		throw cancelled ? new Error('Playback cancelled') : err;
	}
}
