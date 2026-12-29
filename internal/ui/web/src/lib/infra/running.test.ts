// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { madeBy } from './running.js';

test('a copy leads to its container, and a run to its job', () => {
	const of = (role: string, name: string) => madeBy({ name, labels: { 'io.capibox.role': role } });
	expect(of('service', 'shop-api-3f2a1')).toEqual({ kind: 'container', name: 'shop-api' });
	expect(of('job', 'backup-9')).toEqual({ kind: 'job', name: 'backup' });
	expect(of('service', 'site')).toBeNull();
	expect(of('other', 'site-3f2a1')).toBeNull();
	expect(madeBy({ name: 'site-3f2a1' })).toBeNull();
});
