import { api } from './client';
import type {
	ActivityLogGroup,
	ActivityTimeline,
	AgentConfig,
	AgentConfigOverride,
	AgentProfile,
	AgentProfileDetail,
	AppActivityEntry,
	AuditEvent,
	DeviceConfigState,
	DiskActivityEntry,
	Inventory,
	ReleaseInfo,
	ScheduledJob,
	ScreenshotEntry,
	UserPreset
} from './types';

export const devicesApi = {
	inventory: () => api.get<Inventory>('/inventory'),
	changes: (since: number) => api.get<number>(`/inventory/changes?since=${since}`),
	remove: (id: number) => api.del(`/devices/${id}`),
	updateNotes: (id: number, notes: string) => api.put<{ notes: string }>(`/devices/${id}/notes`, { notes }),
	setAudio: (id: number, payload: { Output?: string; Input?: string; Default?: boolean; Volume?: number; Muted?: boolean }) =>
		api.post(`/devices/${id}/audio`, payload),
	getConfig: (id: number) => api.get<DeviceConfigState>(`/devices/${id}/config`),
	updateConfig: (id: number, overrides: AgentConfigOverride | null) =>
		api.put<DeviceConfigState>(`/devices/${id}/config`, { overrides }),
	applyProfile: (id: number, profile_id: number) =>
		api.post<DeviceConfigState>(`/devices/${id}/config/apply-profile`, { profile_id }),
	createGroup: (name: string) => api.post('/groups', name),
	createInvite: (group: string) => api.post<string>('/invite', group)
};

export const profilesApi = {
	list: () => api.get<AgentProfile[]>('/profiles'),
	listGroup: (group: string) => api.get<AgentProfile[]>(`/groups/${encodeURIComponent(group)}/profiles`),
	get: (id: number) => api.get<AgentProfileDetail>(`/profiles/${id}`),
	create: (group: string, body: { name: string; description?: string; settings: AgentConfig }) =>
		api.post<AgentProfileDetail>(`/groups/${encodeURIComponent(group)}/profiles`, body),
	update: (id: number, body: { name: string; description?: string; note?: string; settings: AgentConfig }) =>
		api.put<AgentProfileDetail>(`/profiles/${id}`, body),
	remove: (id: number) => api.del(`/profiles/${id}`),
	apply: (id: number, onlyOutdated = true) =>
		api.post<{ updated: number; version: number }>(`/profiles/${id}/apply`, { only_outdated: onlyOutdated })
};

export const activityApi = {
	appDates: (id: number) => api.get<ActivityLogGroup[]>(`/devices/${id}/activity/apps`),
	appsByDate: (id: number, date: string) =>
		api.get<AppActivityEntry[]>(`/devices/${id}/activity/apps?date=${encodeURIComponent(date)}`),
	diskDates: (id: number) => api.get<ActivityLogGroup[]>(`/devices/${id}/activity/disk`),
	diskByDate: (id: number, date: string) =>
		api.get<DiskActivityEntry[]>(`/devices/${id}/activity/disk?date=${encodeURIComponent(date)}`),
	screenshotDates: (id: number) => api.get<ActivityLogGroup[]>(`/devices/${id}/activity/screenshots`),
	screenshotsByDate: (id: number, date: string) =>
		api.get<ScreenshotEntry[]>(`/devices/${id}/activity/screenshots?date=${encodeURIComponent(date)}`),
	screenshotImage: (id: number, shotId: number) =>
		api.blob(`/devices/${id}/activity/screenshots/${shotId}/image`),
	deleteScreenshot: (id: number, shotId: number) =>
		api.del(`/devices/${id}/activity/screenshots/${shotId}`),
	timeline: (id: number, at: string, windowSec = 120) =>
		api.get<ActivityTimeline>(`/devices/${id}/activity/timeline?at=${encodeURIComponent(at)}&window=${windowSec}`)
};

export interface AuditQuery {
	q?: string;
	device?: string | number;
	username?: string;
	action?: string;
	category?: string;
	severity?: string;
	result?: string;
	errors_only?: boolean;
	from?: string;
	to?: string;
	sort?: string;
	limit?: number;
}

export function buildAuditParams(query: AuditQuery | number = {}): string {
	const q: AuditQuery = typeof query === 'number' ? (query ? { device: query } : {}) : query;
	const p = new URLSearchParams();
	if (q.q?.trim()) p.set('q', q.q.trim());
	if (q.device !== undefined && String(q.device).trim()) p.set('device', String(q.device).trim());
	if (q.username?.trim()) p.set('username', q.username.trim());
	if (q.action?.trim()) p.set('action', q.action.trim());
	if (q.category?.trim()) p.set('category', q.category.trim());
	if (q.severity?.trim()) p.set('severity', q.severity.trim());
	if (q.result?.trim()) p.set('result', q.result.trim());
	if (q.errors_only) p.set('errors_only', 'true');
	if (q.from?.trim()) p.set('from', q.from.trim());
	if (q.to?.trim()) p.set('to', q.to.trim());
	if (q.sort?.trim()) p.set('sort', q.sort.trim());
	if (q.limit && q.limit > 0) p.set('limit', String(q.limit));
	const s = p.toString();
	return s ? `?${s}` : '';
}

export const opsApi = {
	audit: (query: AuditQuery | number = {}) => api.get<AuditEvent[]>(`/audit${buildAuditParams(query)}`),
	auditCsv: (query: AuditQuery = {}) => {
		const qs = buildAuditParams(query);
		return api.blob(`/audit${qs ? `${qs}&format=csv` : '?format=csv'}`);
	},
	releases: () => api.get<ReleaseInfo[]>('/releases'),
	syncReleases: () => api.post('/releases/sync'),
	schedules: () => api.get<ScheduledJob[]>('/schedules'),
	actions: () => api.get<unknown[]>('/actions'),
	iamPermissions: () => api.get<{ id: string; category: string; name: string; description: string; sensitive?: boolean }[]>('/iam/permissions'),
	iamAccounts: () => api.get<unknown[]>('/iam/accounts'),
	iamGroups: () => api.get<unknown[]>('/iam/groups'),
	iamRoles: () => api.get<unknown[]>('/iam/roles'),
	iamPolicies: () => api.get<unknown[]>('/iam/policies')
};

export const presetsApi = {
	list: (kind: string) => api.get<UserPreset[]>(`/presets?kind=${encodeURIComponent(kind)}`),
	create: (body: { Kind: string; Name: string; Payload: string }) => api.post<UserPreset>('/presets', body),
	remove: (id: number) => api.del(`/presets/${id}`)
};
