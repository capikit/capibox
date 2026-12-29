// Making a project: a name, then its page.
import { goto } from '$app/navigation';
import { toast } from 'svelte-sonner';
import { api, ApiError } from '#lib/api.js';
import { askText } from '#lib/ask/ask.svelte.js';
import { wsPath } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';
import type { Project } from '#lib/types.js';
import { refreshProjects } from './scope.svelte.js';

export const projectPage = (id: string) => `/project/${id}`;

/** Asks for a name and makes a project, which becomes the one shown. */
export async function newProject() {
	const name = await askText({ title: t('New project'), body: t('project.new.body'), label: t('Name'), action: t('Create'), max: 200 });
	if (!name) return;
	try {
		const made = await api.post<Project>(wsPath('/projects'), { name });
		await refreshProjects();
		await goto(projectPage(made.id));
	} catch (e) {
		toast.error(e instanceof ApiError ? e.message : t('error.generic'));
	}
}
