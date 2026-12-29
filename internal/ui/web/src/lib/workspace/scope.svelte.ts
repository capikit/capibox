import { api } from '#lib/api.js';
import { session, workspaceName, ws as openWorkspace, wsPath } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';
import type { Project } from '#lib/types.js';

// The project the whole panel shows: every project ('' = all), the items in
// no project ('none'), or one project (its id). One choice per workspace,
// kept in this browser; the list pages also show it in their address as
// ?project=, so a link opens the same view.

export const NONE = 'none';

export const scope = $state({
	/** '' every project, 'none' items in no project, or a project id. */
	project: '',
	projects: [] as Project[],
	/** The workspace the choice and the projects were loaded for. */
	ws: ''
});

const key = (ws: string) => `capibox.project.${ws}`;

/** Reads the workspace's saved choice and loads its projects. */
export async function loadScope() {
	const ws = session.wsId;
	if (!ws) return;
	if (scope.ws !== ws) {
		scope.ws = ws;
		scope.project = localStorage.getItem(key(ws)) ?? '';
		scope.projects = [];
	}
	await refreshProjects();
}

/** Loads the projects again (after one is created, renamed or deleted). */
export async function refreshProjects() {
	const ws = session.wsId;
	const list = await api.get<Project[]>(wsPath('/projects')).catch(() => null);
	if (!list || ws !== session.wsId) return;
	scope.projects = list;
	// A project deleted elsewhere: back to every project.
	if (scope.project && scope.project !== NONE && !list.some((p) => p.id === scope.project)) setScope('');
}

export function setScope(v: string) {
	// An id that is not a project of this workspace (an old link): every project.
	if (v && v !== NONE && scope.projects.length && !scope.projects.some((p) => p.id === v)) v = '';
	scope.project = v;
	if (!scope.ws) return;
	if (v) localStorage.setItem(key(scope.ws), v);
	else localStorage.removeItem(key(scope.ws));
}

/** The name of the choice, for the selector and empty states. */
export function scopeLabel(v = scope.project): string {
	if (!v) return t('All projects');
	if (v === NONE) return t('No project');
	return scope.projects.find((p) => p.id === v)?.name ?? t('All projects');
}

/** What a page lists: the project chosen, or the workspace. */
export const placeName = (): string => (scope.project ? scopeLabel() : workspaceName(openWorkspace()));

/** The project new items go into: the one chosen, or none. */
export function newProjectId(): string {
	return scope.project && scope.project !== NONE ? scope.project : '';
}
