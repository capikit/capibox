export type Role = 'owner' | 'admin' | 'editor' | 'viewer';
export interface User { id: string; email: string; name: string; isAdmin: boolean; locale: string; welcomed: boolean; createdAt: string; disabledAt?: string; lastLoginAt?: string }
export interface Invite { id: string; label: string; createdAt: string; expiresAt: string; usedAt?: string; usedBy?: string }
export interface Workspace { id: string; name: string; role: Role; createdAt?: string; system?: boolean }

/** A project with how many resources are in it: together, and of each kind. */
export interface Project { id: string; name: string; description: string; infra: number; kinds: Record<string, number>; createdAt: string; updatedAt: string }

export interface AuditEvent {
	id: string; workspaceId: string; projectId?: string; userId?: string; userName?: string; actor: 'user' | 'agent' | 'system'; action: string;
	target?: string; targetName?: string; ip?: string; via?: string; details?: Record<string, any>; createdAt: string;
}

/** A file or a folder of a volume. */
export interface VolumeEntry { name: string; dir: boolean; size: number; modTime: string }

/** A container that runs now, whatever made it (GET /containers). */
export interface ContainerInfo {
	id: string; name: string; image: string; state: string; exitCode: number; createdAt: string; startedAt?: string;
	labels?: Record<string, string>; ports?: { host: number; container: number; hostIp?: string }[];
}
/** What a running container uses now (GET /infra/usage); cpuPercent 100 is one core. */
export interface ContainerUsage {
	id: string; name: string; cpuPercent: number; memoryBytes: number; memoryLimitBytes?: number; cpuLimit?: number;
}
export interface UsageReport { available: boolean; note?: string; containers: ContainerUsage[] }
export interface ContainerLog { time?: string; stream?: string; text: string; /** The copy that wrote it, when a container has several. */ copy?: string }
