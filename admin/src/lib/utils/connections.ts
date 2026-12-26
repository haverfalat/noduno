export interface ConnEvent {
	id: number;
	at: string;
	event: string;
	duration_s: number;
}

export interface ConnSession {
	start: number;
	end: number;
	ongoing: boolean;
}

export function parseUtc(s: string): number {
	return Date.parse(s.replace(' ', 'T') + 'Z');
}

export function buildSessions(events: ConnEvent[], online: boolean, lastSeen: string, now = Date.now()): ConnSession[] {
	const sorted = [...events].sort((a, b) => parseUtc(a.at) - parseUtc(b.at) || a.id - b.id);
	const out: ConnSession[] = [];
	let open: number | null = null;
	for (const e of sorted) {
		const t = parseUtc(e.at);
		if (Number.isNaN(t)) continue;
		if (e.event === 'connected') {
			if (open !== null) out.push({ start: open, end: t, ongoing: false });
			open = t;
		} else if (e.event === 'disconnected' || e.event === 'decommissioned') {
			if (open !== null) {
				out.push({ start: open, end: t, ongoing: false });
				open = null;
			} else if (e.duration_s > 0) {
				out.push({ start: t - e.duration_s * 1000, end: t, ongoing: false });
			}
		}
	}
	if (open !== null) {
		if (online) {
			out.push({ start: open, end: now, ongoing: true });
		} else {
			const seen = lastSeen ? parseUtc(lastSeen) : open;
			out.push({ start: open, end: Math.max(open, Number.isNaN(seen) ? open : seen), ongoing: false });
		}
	}
	return out;
}

export function clipSessions(sessions: ConnSession[], from: number, to: number): { start: number; end: number }[] {
	const out: { start: number; end: number }[] = [];
	for (const s of sessions) {
		const a = Math.max(s.start, from);
		const b = Math.min(s.end, to);
		if (b > a) out.push({ start: a, end: b });
	}
	return out;
}

export function totalSeconds(parts: { start: number; end: number }[]): number {
	return Math.round(parts.reduce((n, p) => n + (p.end - p.start), 0) / 1000);
}
