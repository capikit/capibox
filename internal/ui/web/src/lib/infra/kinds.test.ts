// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, it } from 'bun:test';
import { apiPath, argValues, mapRows, opensAt, parseOne, patchOf, rowsToMap, sectionsOf, show, stateLabel, template, tone, toYAML } from './kinds.js';
import { test } from 'bun:test';
import { KINDS, isKind, pageOf } from './address.js';
import { sections } from './sections.js';

describe('kinds', () => {
	it('asks the API at its addresses, and shows pages at the panel\'s', () => {
		expect(apiPath('image', 'ghcr.io/me/app:2')).toBe('/infra/image/ghcr.io%2Fme%2Fapp%3A2');
		expect(apiPath('volume')).toBe('/infra/volume');
		expect(pageOf('image', 'ghcr.io/me/app:2')).toBe('/image/ghcr.io%2Fme%2Fapp%3A2');
		expect(pageOf('volume')).toBe('/volume');
	});
	it('has a page for each kind of the menu, and for nothing else', () => {
		const menu = sections.flatMap((s) => s.items).filter((k) => k !== 'running');
		expect([...menu].sort()).toEqual([...KINDS].sort());
		for (const other of ['running', 'settings', 'project', 'login', 'infra', '']) expect(isKind(other)).toBe(false);
	});
	it('draws states', () => {
		expect(tone({ state: 'ready' })).toBe('ok');
		expect(tone({ state: 'progressing' })).toBe('busy');
		expect(tone({ state: 'failed' })).toBe('bad');
		expect(tone({ state: 'idle' })).toBe('off');
		expect(tone(undefined)).toBe('off');
	});
	it('says a state in the word that fits', () => {
		const say = (kind: string, reason?: string) => stateLabel({ kind, status: { state: 'progressing', reason } });
		expect(say('container', 'Starting')).toBe('Starting');
		expect(say('container', 'Updating')).toBe('infra.reason.Updating');
		expect(say('container', 'Paused')).toBe('infra.reason.Paused');
		expect(say('job')).toBe('Running');
		expect(stateLabel({ kind: 'container' })).toBe('Unknown');
		expect(stateLabel({ kind: 'job', status: { state: 'idle' } })).toBe('Idle');
		expect(stateLabel({ kind: 'secret', status: { state: 'idle' } })).toBe('Not in use');
		expect(stateLabel({ kind: 'volume', status: { state: 'ready' } })).toBe('In use');
		expect(stateLabel({ kind: 'volume', status: { state: 'failed' } })).toBe('Failed');
	});
	it('opens a domain at the address the server gives, and nothing else', () => {
		const at = (url: unknown, kind = 'domain') => opensAt({ kind, name: 'shop.example.com', status: { state: 'ready', details: { url } } });
		expect(at('https://shop.example.com:8443')).toBe('https://shop.example.com:8443');
		expect(at('http://shop.localhost:7171')).toBe('http://shop.localhost:7171');
		expect(at(undefined)).toBe('');
		expect(at('javascript:alert(1)')).toBe('');
		expect(at('https://shop.example.com', 'container')).toBe('');
		expect(opensAt({ kind: 'domain', name: 'shop.example.com' })).toBe('');
	});
	it('edits a resource as its file', () => {
		const r = { kind: 'container', name: 'api', image: 'a:1', copies: 2, status: { state: 'ready' }, meta: {} };
		const y = toYAML(r);
		expect(y).toContain('copies: 2');
		expect(y).not.toContain('status');
		expect(toYAML(r, { fields: [{ name: 'image' }, { name: 'copies' }] })).toBe('kind: container\nname: api\nimage: a:1\ncopies: 2\n');
		expect(parseOne(y)).toEqual({ kind: 'container', name: 'api', image: 'a:1', copies: 2 });
		expect(() => parseOne('- a\n- b')).toThrow();
		expect(() => parseOne('')).toThrow();
	});
	it('removes what the file no longer has', () => {
		const before = { kind: 'container', name: 'api', project: 'Web', labels: { a: 'b' }, image: 'a:1', ports: [80] };
		const p = patchOf(before, { kind: 'container', name: 'api', image: 'a:2', status: {} });
		expect(p).toEqual({ kind: 'container', name: 'api', image: 'a:2', ports: null, labels: { a: '' }, project: 'none' });
		expect(patchOf(before, { ...before, labels: { c: 'd' } }).labels).toEqual({ c: 'd', a: '' });
	});
	it('starts new files', () => {
		expect(template({ name: 'container', fields: [] })).toContain('port: 80');
		expect(template({ name: 'thing', fields: [{ name: 'size', required: true }, { name: 'x' }] })).toBe('kind: thing\nname: \nsize: \n');
	});
	it('shows values and reads action forms', () => {
		expect(show(null)).toBe('—');
		expect(show('hi')).toBe('hi');
		expect(show({ a: 1 })).toBe('a: 1');
		const args = [
			{ name: 'tail', type: 'int' },
			{ name: 'cmd', type: 'strings' },
			{ name: 'noCache', type: 'bool' },
			{ name: 'path', type: 'string' }
		];
		expect(argValues(args, { tail: '20', cmd: 'ls  -l', noCache: false, path: '' })).toEqual({ tail: 20, cmd: ['ls', '-l'] });
		expect(argValues(args, { noCache: true, path: 'a' })).toEqual({ noCache: true, path: 'a' });
		const env = [{ name: 'env', type: 'map', help: '' }];
		expect(argValues(env, { env: 'REGION=north\n\n A = 1=2 \nEMPTY' })).toEqual({ env: { REGION: 'north', A: '1=2', EMPTY: '' } });
	});
});

describe('form helpers', () => {
	test('sections in the order the fields come, general first', () => {
		const k = {
			name: 'job', title: 'Job', help: '', create: true, edit: true, delete: true,
			fields: [{ name: 'image', type: 'string', help: '', section: 'general' }, { name: 'env', type: 'map', help: '', section: 'run' }, { name: 'retries', type: 'int', help: '', section: 'runs' }, { name: 'command', type: 'strings', help: '', section: 'run' }]
		};
		expect(sectionsOf(k)).toEqual(['general', 'run', 'runs']);
	});
	test('a map goes to rows and back; braces are YAML', () => {
		const rows = mapRows({ MODE: 'prod', DB: { secret: 'db', key: 'password' } });
		expect(rows[0]).toEqual({ key: 'MODE', value: 'prod' });
		expect(rows[1].value).toBe('{ secret: db, key: password }');
		expect(rowsToMap([...rows, { key: '', value: 'x' }])).toEqual({ MODE: 'prod', DB: { secret: 'db', key: 'password' } });
		expect(rowsToMap([{ key: ' ', value: '' }])).toBeUndefined();
		expect(rowsToMap([{ key: 'A', value: '{ not yaml' }])).toEqual({ A: '{ not yaml' });
		expect(mapRows(null)).toEqual([]);
	});
});
