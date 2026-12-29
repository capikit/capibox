import { defineParams } from '@sveltejs/kit/params';
// The build reads this file as it is, before #lib and .js endings mean anything.
import { isKind } from './lib/infra/address.ts';

export const params = defineParams({
	/** A kind of resource: an address that names none is no page. */
	kind: (name) => (isKind(name) ? name : undefined)
});
