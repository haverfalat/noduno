import { openSession, type RemoteSession } from '$api/session';
import { bgTasks } from '$stores/bgTasks.svelte';
import { encodeBase64, pcmRMS, startLocalAudioCapture, type LocalAudioCapture } from '$utils/media';

interface TalkOptions {
	targets: { ID: number; Host: string }[];
	mode: 'mic' | 'system';
	mic: string;
	output: string;
	onLevel?: (level: number) => void;
	onStop?: (error?: string) => void;
}

export async function startTalkback(opts: TalkOptions) {
	const sessions = new Map<RemoteSession, string>();
	const rate = 24000;
	let capture: LocalAudioCapture | undefined;
	let lastLevel = 0;
	const task = bgTasks.begin({ kind: 'audio', label: 'Connecting audio', onStop: () => stop() });

	function stop(error?: string) {
		task.finish();
		capture?.stop();
		for (const s of sessions.keys()) {
			s.send({ kind: 'talk_stop' });
			s.close();
		}
		sessions.clear();
		opts.onStop?.(error);
	}

	function sync() {
		const target = sessions.size === 1 ? [...sessions.values()][0] : sessions.size + ' devices';
		task.update({ label: (opts.mode === 'system' ? 'Sharing sound with ' : 'Talking to ') + target });
	}

	try {
		await Promise.allSettled(opts.targets.map(async d => {
			const s = await openSession(d.ID, 'audio');
			if (!task.active) return s.close();
			sessions.set(s, d.Host);
			s.onMessage(msg => { if (msg.kind === 'error') s.close(); });
			s.onClose(() => {
				if (!sessions.delete(s) || !capture) return;
				if (sessions.size) sync();
				else stop('Audio disconnected');
			});
			s.send({ kind: 'talk_start', device: opts.output, sample_rate: rate, channels: 1 });
		}));
		if (!task.active || !sessions.size) throw new Error('No audio connection');
		capture = await startLocalAudioCapture({
			mode: opts.mode,
			deviceId: opts.mic,
			sampleRate: rate,
			onEnded: () => stop(),
			onChunk: pcm => {
				if (!task.active) return;
				const payload = { kind: 'talk_data', sample_rate: rate, channels: 1, data: encodeBase64(pcm) };
				for (const s of sessions.keys()) s.send(payload);
				const now = performance.now();
				if (now - lastLevel >= 100) {
					lastLevel = now;
					const progress = Math.min(1, pcmRMS(pcm) * 2.5);
					task.update({ progress });
					opts.onLevel?.(Math.round(progress * 100));
				}
			}
		});
		if (!task.active || !sessions.size) throw new Error('Audio stopped');
		sync();
		return () => stop();
	} catch (err) {
		stop();
		throw err;
	}
}
