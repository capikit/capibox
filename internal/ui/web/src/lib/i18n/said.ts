// What the server answers comes in English. said.json holds the pt-BR and es
// versions of the messages people meet most, keyed by the English text, as
// infra.json does for the kinds ({1} stands for what the server writes there;
// a Go test keeps the two in step). One nobody translated shows in English.
import { dict } from './dict';
import type { Locale } from './index.svelte.js';
import saidTexts from './said.json';

const texts = saidTexts as unknown as Record<string, [string, string]>;
const place = /\{\d\}/;
const patterns = Object.entries(texts)
	.filter(([en]) => place.test(en))
	.sort(([a], [b]) => b.length - a.length) // "there is no volume {1}" is also the beginning of a longer one
	.map(([en, row]) => ({
		re: new RegExp('^' + en.split(/\{\d\}/).map((s) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('"?(.+?)"?') + '$', 's'),
		row,
		/** what follows a colon at the end is the reason: a message of its own */
		reason: /: \{(\d)\}$/.exec(en)?.[1]
	}));

/** The fields people fill in, by the name they have in the API. */
const fields: Record<string, string> = { name: 'Name', email: 'E-mail', password: 'Password' };

/** A message as a sentence of its own: the server writes them in lower case. */
export const sentence = (s: string) => s[0].toUpperCase() + s.slice(1);

/** A message of the server in a language; field is the one it is about. */
export function said(message: string, field: string | undefined, locale: Locale): string {
	const i = locale === 'en' ? 0 : locale === 'pt-BR' ? 1 : 2;
	const bare = field && message.startsWith(field + ': ') ? message.slice(field.length + 2) : message;
	if (field && bare === 'required' && fields[field]) return dict['said.required'][i].replace('{field}', dict[fields[field]][i]);
	if (texts[bare]) return i ? texts[bare][i - 1] : sentence(bare);
	for (const { re, row, reason } of patterns) {
		const m = re.exec(bare);
		if (m) return i ? row[i - 1].replace(/\{(\d)\}/g, (_, k) => (k === reason ? said(m[k], field, locale) : m[k])) : sentence(bare);
	}
	return message;
}
