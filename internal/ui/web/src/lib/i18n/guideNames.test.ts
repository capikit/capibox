// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { dict } from './dict';
import infraTexts from './infra.json';
import saidTexts from './said.json';
import { sentence } from './said';

// In the pages of docs/ a text in bold is a name on the screen: a button, a
// menu, a field. Each one has to be among the English texts of the panel, so
// that a page never sends somebody to a button that is not there.

const docs = path.resolve(import.meta.dir, '../../../../../../docs');

const screen = new Set([
	...Object.values(dict).map(([en]) => en),
	...Object.keys(infraTexts),
	...Object.keys(saidTexts).map(sentence) // what the server answers, as the screen shows it
]);

/** The texts in bold of a page, outside code. */
function bold(page: string): string[] {
	const prose = page.replace(/^( *)```[\s\S]*?^\1```.*$/gm, '').replace(/`[^`\n]*`/g, '');
	return [...new Set([...prose.matchAll(/\*\*(.+?)\*\*/g)].map((m) => m[1].trim()))];
}

test('the texts in bold are read outside code', () => {
	const page = 'Choose **Settings** → **Members**, not `**this**`.\n\n```bash\necho **nor this**\n```\n\n**Settings** again.';
	expect(bold(page)).toEqual(['Settings', 'Members']);
});

for (const file of readdirSync(docs).filter((f) => f.endsWith('.md'))) {
	test(`docs/${file}: every name in bold is on the screen`, () => {
		expect(bold(readFileSync(path.join(docs, file), 'utf8')).filter((name) => !screen.has(name))).toEqual([]);
	});
}
