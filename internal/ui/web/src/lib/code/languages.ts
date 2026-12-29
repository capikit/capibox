// The languages the code editor knows: highlighting, suggestions, checks as
// you type, the indentation each one is written with, and the file names that
// tell which one a file is.
import type { Extension } from '@codemirror/state';
import { StreamLanguage, type StreamParser } from '@codemirror/language';
import { autocompletion } from '@codemirror/autocomplete';
import { linter, type Diagnostic } from '@codemirror/lint';
import { json, jsonParseLinter } from '@codemirror/lang-json';
import { css } from '@codemirror/legacy-modes/mode/css';
import { dockerFile } from '@codemirror/legacy-modes/mode/dockerfile';
import { typescript } from '@codemirror/legacy-modes/mode/javascript';
import { nginx } from '@codemirror/legacy-modes/mode/nginx';
import { properties } from '@codemirror/legacy-modes/mode/properties';
import { python } from '@codemirror/legacy-modes/mode/python';
import { shell } from '@codemirror/legacy-modes/mode/shell';
import { standardSQL } from '@codemirror/legacy-modes/mode/sql';
import { toml } from '@codemirror/legacy-modes/mode/toml';
import { html, xml } from '@codemirror/legacy-modes/mode/xml';
import { yaml } from '@codemirror/legacy-modes/mode/yaml';
import { parseDocument } from 'yaml';

/** How a language is indented: a number of spaces, or a tab. */
export type Indent = '2' | '4' | 'tab';

export interface Language {
	id: string;
	label: string;
	/** The name the editor's tab shows for a piece of code without a file. */
	file: string;
	indent: Indent;
	/** Whether "Format document" can rebuild the text (JSON), not only tidy it. */
	formats?: boolean;
}

export const LANGUAGES: Language[] = [
	{ id: 'yaml', label: 'YAML', file: 'file.yaml', indent: '2' },
	{ id: 'json', label: 'JSON', file: 'data.json', indent: '2', formats: true },
	{ id: 'dockerfile', label: 'Dockerfile', file: 'Dockerfile', indent: '4' },
	{ id: 'toml', label: 'TOML', file: 'file.toml', indent: '2' },
	{ id: 'ini', label: 'INI', file: 'file.conf', indent: '2' },
	{ id: 'nginx', label: 'Nginx', file: 'nginx.conf', indent: '4' },
	{ id: 'html', label: 'HTML', file: 'index.html', indent: '2' },
	{ id: 'xml', label: 'XML', file: 'file.xml', indent: '2' },
	{ id: 'css', label: 'CSS', file: 'style.css', indent: '2' },
	{ id: 'shell', label: 'Shell', file: 'main.sh', indent: '2' },
	{ id: 'python', label: 'Python', file: 'main.py', indent: '4' },
	{ id: 'javascript', label: 'JavaScript', file: 'main.js', indent: '2' },
	{ id: 'sql', label: 'SQL', file: 'query.sql', indent: '2' },
	{ id: 'plain', label: 'Text', file: 'file.txt', indent: '2' }
];

export const language = (id: string): Language => LANGUAGES.find((l) => l.id === id) ?? LANGUAGES[LANGUAGES.length - 1];

const BY_EXT: Record<string, string> = {
	js: 'javascript', mjs: 'javascript', cjs: 'javascript', ts: 'javascript', py: 'python',
	sh: 'shell', bash: 'shell', zsh: 'shell', env: 'shell', sql: 'sql', json: 'json', yaml: 'yaml', yml: 'yaml', toml: 'toml',
	ini: 'ini', conf: 'ini', cfg: 'ini', cnf: 'ini', properties: 'ini', html: 'html', htm: 'html', xml: 'xml', svg: 'xml', css: 'css'
};

/** The language a file name points at ('plain' when it says nothing). */
export function detect(name: string): string {
	const base = (name.split('/').pop() ?? '').toLowerCase();
	if (!base) return 'plain';
	if (base === 'dockerfile' || base.startsWith('dockerfile.')) return 'dockerfile';
	if (base === 'nginx.conf' || name.includes('/nginx/')) return 'nginx';
	if (base.startsWith('.env')) return 'shell';
	return BY_EXT[base.includes('.') ? base.split('.').pop()! : ''] ?? 'plain';
}

// YAML is read with a real parser as you type: a wrong indent or a tab shows
// on its line before the file reaches the server.
const yamlLinter = linter((view) => {
	const text = view.state.doc.toString();
	if (!text.trim()) return [];
	const out: Diagnostic[] = [];
	const add = (list: { pos: [number, number]; message: string }[], severity: 'error' | 'warning') => {
		for (const e of list) {
			const from = Math.min(e.pos[0], text.length);
			const to = Math.min(Math.max(e.pos[1], from + 1), text.length);
			out.push({ from, to: Math.max(to, from), severity, message: e.message.split('\n')[0].replace(/ at line \d+, column \d+:?$/, '') });
		}
	};
	try {
		const doc = parseDocument(text, { prettyErrors: false });
		add(doc.errors, 'error');
		add(doc.warnings, 'warning');
	} catch {
		// Several documents in one file are fine here; the parser only takes one.
	}
	return out;
});

const modes: Record<string, StreamParser<unknown>> = {
	css,
	dockerfile: dockerFile,
	html,
	ini: properties,
	javascript: typescript,
	nginx,
	python,
	shell,
	sql: standardSQL,
	toml,
	xml,
	yaml
};

/** What CodeMirror needs for a language. */
export function languageExtension(id: string): Extension {
	if (id === 'json') return [json(), linter(jsonParseLinter()), autocompletion()];
	const mode = modes[id];
	return [mode ? StreamLanguage.define(mode) : [], id === 'yaml' ? yamlLinter : [], autocompletion()];
}
