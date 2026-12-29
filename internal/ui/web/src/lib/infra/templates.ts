import type { Resource } from './kinds.js';

// What the form of a kind offers to pick from: the ready structures
// (templates) this server has, and what the workspace has already.

export interface Ask {
	help: string;
	login: string[];
}
export interface Template {
	template: string;
	title: string;
	help: string;
	brand?: string;
	versions?: string[];
	with?: Record<string, Ask>;
	container: Record<string, unknown>;
}
export interface Choices {
	templates: Template[];
	containers: Resource[];
	/** The services people made: a container's own is reached by its name. */
	services: Resource[];
	/** The logins of private registries. */
	registries: Resource[];
	/** Whether a domain here may lead to capibox's own pages. */
	panel: boolean;
}

/** A new container started from a template, or from an image of one's own
 *  (''). Only what the last choice filled in goes: the name and what was
 *  typed stay. */
export function startFrom(obj: Resource, template: string): Resource {
	const { template: _t, with: _w, image: _i, port, ...rest } = obj;
	if (template) return { ...rest, template } as Resource;
	return { ...rest, ...(port === undefined ? {} : { port }), image: '' } as Resource;
}

/** The image of a template at another of its versions: postgres:17 → postgres:16. */
export function imageAt(t: Template, version: string): string {
	const image = String(t.container.image ?? '');
	const colon = image.lastIndexOf(':');
	const base = colon > image.lastIndexOf('/') ? image.slice(0, colon) : image;
	return `${base}:${version}`;
}

/** The containers that can be what a template asks for. */
export const answers = (ask: Ask, containers: Resource[]): string[] =>
	containers.filter((c) => ask.login.includes((c.login as { type?: string } | undefined)?.type ?? '')).map((c) => c.name);
