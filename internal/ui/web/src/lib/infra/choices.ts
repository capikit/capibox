import { api } from '#lib/api.js';
import { ws, wsPath } from '#lib/session.svelte.js';
import { apiPath, ownedElsewhere, type Resource } from './kinds.js';
import type { Choices, Template } from './templates.js';

export const noChoices: Choices = { templates: [], containers: [], services: [], registries: [], panel: false };

/** The ready structures a container can start from: none on a server that has
 *  not reached the published list yet and has none of its own. */
export const templates = (): Promise<Template[]> =>
	api
		.post<{ result?: Template[] } | Template[]>(wsPath(`${apiPath('container')}/actions/templates`), { args: {} })
		.then((l) => (Array.isArray(l) ? l : l.result) ?? [], () => []);

/** What the form of a kind offers to pick from; what cannot be read is left out. */
export async function choicesFor(kind: string): Promise<Choices> {
	const list = (k: string) => api.get<Resource[]>(wsPath(apiPath(k))).then((l) => l ?? [], () => []);
	const none = Promise.resolve([] as Resource[]);
	const leads = kind === 'domain';
	const pulls = ['container', 'job', 'image'].includes(kind);
	const [ready, containers, services, registries] = await Promise.all([
		kind === 'container' ? templates() : Promise.resolve([] as Template[]),
		leads || kind === 'container' ? list('container') : none,
		leads ? list('service') : none,
		pulls ? list('registry') : none
	]);
	return {
		templates: ready,
		containers,
		services: services.filter((s) => !ownedElsewhere(s)),
		registries,
		// The panel's own domain is one of the System workspace.
		panel: leads && !!ws()?.system
	};
}
