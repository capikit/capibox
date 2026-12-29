// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import type { AuditEvent } from '#lib/types.js';

// The language shown is kept in a rune, which only the Svelte compiler knows:
// here it is a plain value, in English.
globalThis.$state = (v: unknown) => v;
const { i18n } = await import('#lib/i18n/index.svelte.js');
i18n.locale = 'en';
const { facts, what, who } = await import('./words');

const event = (e: Partial<AuditEvent>): AuditEvent => ({ id: '1', workspaceId: 'w', actor: 'user', action: 'infra.container.created', createdAt: '2026-01-02T03:04:05Z', ...e });

describe('what happened, in words', () => {
	test('every kind is made, changed and deleted with the same words', () => {
		expect(what('infra.container.created')).toBe('created the container');
		expect(what('infra.registry.updated')).toBe('changed the registry login');
		expect(what('infra.addresses.deleted')).toBe('deleted the addresses list');
	});

	test('an action with words of its own keeps them', () => {
		expect(what('infra.container.exec')).toBe('ran a command in');
		expect(what('project.create')).toBe('created the project');
	});

	test('one nobody wrote words for still reads as a sentence', () => {
		expect(what('infra.container.fly-away')).toBe('did “container fly away” on');
	});

	test('who did it', () => {
		expect(who(event({ userName: 'Ana' }))).toBe('Ana');
		expect(who(event({}))).toBe('Someone');
		expect(who(event({ actor: 'system' }))).toBe('capibox');
		expect(who(event({ actor: 'agent', userName: 'Ana' }))).toBe('An AI agent (for Ana)');
	});

	test('the facts beside it', () => {
		expect(facts(event({ details: { fields: ['image', 'env'] } }))).toEqual(['image, env']);
		expect(facts(event({ details: { cmd: 'sh -c ls' } }))).toEqual(['$ sh -c ls']);
		expect(facts(event({ details: { args: { command: ['ls', '-l'] }, exitCode: 0 } }))).toEqual(['$ ls -l', 'exit code 0']);
		expect(facts(event({ details: { cmd: '' } }))).toEqual([]);
	});
});
