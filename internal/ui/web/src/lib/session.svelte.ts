import { api } from './api';
import type { User, Workspace } from './types';
import { setLocale, t, type Locale } from './i18n/index.svelte';

// App-wide state: who is signed in and which workspace is open.
export const session = $state({
	user: null as User | null,
	workspaces: [] as Workspace[],
	wsId: '' as string,
	/** Nothing starts by itself on this server (its setting paused). */
	paused: false,
	loaded: false
});

export function ws(): Workspace | undefined {
	return session.workspaces.find((w) => w.id === session.wsId);
}

/** What a workspace is called on the screen. */
export const workspaceName = (w: Workspace | undefined): string => (w?.system ? t('ws.system') : (w?.name ?? ''));

/** What the person may do in this workspace, as the server decides it
 *  (rolePerms, internal/domain/user.go): what it refuses is not offered. */
export function can(action: 'view' | 'edit' | 'secrets' | 'members' | 'workspace'): boolean {
	const role = ws()?.role;
	if (!role) return false;
	const rank = { viewer: 0, editor: 1, admin: 2, owner: 3 }[role];
	const need = { view: 0, edit: 1, secrets: 2, members: 2, workspace: 3 }[action];
	return rank >= need;
}

export function wsPath(p: string) {
	return `/workspaces/${session.wsId}${p}`;
}

/** Forgets who was signed in, so nothing of the last session is drawn again. */
export function clearSession() {
	session.user = null;
	session.workspaces = [];
	session.wsId = '';
	session.loaded = false;
}

export async function loadSession() {
	const me = await api.get<{ user: User; workspaces: Workspace[]; paused?: boolean }>('/auth/me');
	session.user = me.user;
	session.paused = !!me.paused;
	session.workspaces = me.workspaces;
	const saved = localStorage.getItem('capibox.ws');
	session.wsId = me.workspaces.find((w) => w.id === saved)?.id ?? me.workspaces[0]?.id ?? '';
	if (me.user.locale && !localStorage.getItem('capibox.locale') && ['en', 'pt-BR', 'es'].includes(me.user.locale)) {
		setLocale(me.user.locale as Locale);
	}
	session.loaded = true;
}

/** Changes the language of the panel and of the account: other browsers start
 *  in it, and what the server names for the person is written in it. */
export function chooseLocale(l: Locale) {
	setLocale(l);
	if (session.user) session.user.locale = l;
	api.patch('/auth/me', { locale: l }).catch(() => {});
}

/** Shows another workspace ('' when the person is in none). */
export function switchWorkspace(id: string) {
	session.wsId = id;
	localStorage.setItem('capibox.ws', id);
}
