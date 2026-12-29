import { can } from '#lib/session.svelte.js';
import { ownedElsewhere, type Resource } from './kinds.js';

/** What holds passwords is changed by those who manage secrets. */
const secret = new Set(['secret', 'registry']);

/** Whether this person may create, change and delete what is of a kind. */
export const mayChange = (kind: string) => can(secret.has(kind) ? 'secrets' : 'edit');

/** Whether this person may change or delete a resource here: their role lets
 * them, and it was not made by a container. */
export const writable = (r: Resource) => mayChange(r.kind) && !ownedElsewhere(r);
