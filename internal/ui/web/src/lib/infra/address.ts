// The addresses of the panel's own pages: /container, /container/site,
// /running. The API writes its own (apiPath in kinds.ts), which look alike:
// a link takes one of these, a request one of those.

/** The kinds that have pages, by the names the server gives them. What is
 *  not here (settings, project, login…) is another page, or none. */
export const KINDS = [
	'container',
	'domain',
	'job',
	'volume',
	'secret',
	'firewall',
	'addresses',
	'network',
	'service',
	'image',
	'build',
	'registry',
	'config'
] as const;

export const isKind = (name: string): boolean => (KINDS as readonly string[]).includes(name);

/** The page that sums up the workspace. */
export const OVERVIEW = '/';

/** The page of a kind, or of one resource of it (names may hold / and :). */
export const pageOf = (kind: string, name?: string): string =>
	`/${kind}` + (name === undefined ? '' : `/${encodeURIComponent(name)}`);
