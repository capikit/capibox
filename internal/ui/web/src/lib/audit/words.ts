import { known, t } from '#lib/i18n/index.svelte.js';
import type { AuditEvent } from '#lib/types.js';

/** Who did it, for a person to read. */
export function who(e: AuditEvent): string {
	if (e.actor === 'agent') return e.userName ? t('audit.agentFor', { name: e.userName }) : t('audit.agent');
	if (e.actor === 'system') return 'capibox';
	return e.userName || t('audit.someone');
}

/** What was done, followed by the name of what it was done to. Making,
 *  changing and deleting read the same for every kind; other actions have
 *  their own words. */
export function what(action: string): string {
	const key = 'audit.' + action;
	if (known(key)) return t(key);
	const [area, kind, did, more] = action.split('.');
	if (area === 'infra' && !more && known(`audit.${did}`) && known(`kind.${kind}.the`)) return t(`audit.${did}`, { what: t(`kind.${kind}.the`) });
	// One with no words yet still reads as a sentence.
	return t('audit.other', { action: action.replace(/^infra\./, '').replace(/[._-]/g, ' ') });
}

/** Extra facts worth reading without opening anything. */
export function facts(e: AuditEvent): string[] {
	const d = e.details ?? {};
	const out: string[] = [];
	if (d.version) out.push(t('version {n}', { n: d.version }));
	if (e.action === 'workspace.rename' && d.from) out.push(t('audit.was', { name: String(d.from) }));
	if (d.role) out.push(t('role.' + d.role));
	if (d.image) out.push(String(d.image));
	if (Array.isArray(d.fields)) out.push(d.fields.join(', '));
	const command = d.cmd ?? d.args?.command;
	if (command?.length) out.push('$ ' + (Array.isArray(command) ? command.join(' ') : command));
	if (d.exitCode !== undefined) out.push(t('exit code {n}', { n: d.exitCode }));
	if (typeof d.error === 'string' && d.error) out.push(d.error);
	return out;
}
