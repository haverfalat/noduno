export interface PermissionDef {
	id: string;
	category: string;
	name: string;
	description: string;
	sensitive?: boolean;
}

export interface RoleAssignment {
	role_id: number;
	role_name: string;
	scope_type: string;
	scope_id: string;
}

export interface DirectPermission {
	permission: string;
	effect: 'allow' | 'deny';
	scope_type: string;
	scope_id: string;
}

export interface IAMAccount {
	username: string;
	display_name?: string;
	email?: string;
	status: string;
	admin: boolean;
	notes?: string;
	last_login?: string;
	sessions?: number;
	groups?: string[];
	roles?: RoleAssignment[];
	direct_permissions?: DirectPermission[];
}

export interface AccountGroup {
	id: number;
	name: string;
	description?: string;
	parent_id?: number | null;
	parent_name?: string;
	owner?: string;
	members?: string[];
	roles?: RoleAssignment[];
}

export interface IAMRole {
	id: number;
	name: string;
	description?: string;
	system: boolean;
	permissions?: string[];
}

export interface PolicyCondition {
	device_group?: string;
	time_window?: string;
}

export interface PolicySubject {
	subject_type: 'user' | 'group' | 'role';
	subject_id: string;
}

export interface IAMPolicy {
	id: number;
	name: string;
	description?: string;
	effect: 'allow' | 'deny';
	permissions?: string[];
	scope_type: string;
	scope_id?: string;
	conditions?: PolicyCondition;
	subjects?: PolicySubject[];
	enabled: boolean;
	priority?: number;
}

export interface EffectiveDecision {
	permission: string;
	scope_type: string;
	scope_id: string;
	allowed: boolean;
	reason: string;
	sources?: string[];
	restrictions?: string[];
}

export function formatScope(scopeType: string, scopeId?: string): string {
	if (scopeType === 'device_group') return `Device Group: ${scopeId || '-'}`;
	if (scopeType === 'device') return `Device #${scopeId || '-'}`;
	return 'Global (All Devices)';
}
