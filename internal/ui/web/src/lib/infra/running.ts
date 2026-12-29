import type { ContainerInfo } from '#lib/types.js';

// What a running container is a copy or a run of. The server names it after
// the container or the job, with a few characters more (site-3f2a1).

const kinds: Record<string, string> = { service: 'container', job: 'job' };

export function madeBy(c: Pick<ContainerInfo, 'name' | 'labels'>): { kind: string; name: string } | null {
	const kind = kinds[c.labels?.['io.capibox.role'] ?? ''];
	const name = /^(.+)-[\da-f]{1,5}$/.exec(c.name)?.[1];
	return kind && name ? { kind, name } : null;
}
