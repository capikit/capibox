// The notes of a release, written in Markdown on the page it is published on:
// headings, lists, links and code, as HTML. They come from outside, so what
// they may hold is a short list: HTML typed in them shows as it was typed, and
// nothing in them loads a picture or runs.
import DOMPurify from 'dompurify';
import { Marked, type Tokens } from 'marked';

const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

const md = new Marked({
	gfm: true,
	renderer: {
		html: ({ text }: Tokens.HTML | Tokens.Tag) => esc(text),
		image: ({ text }: Tokens.Image) => esc(text)
	}
});

// Links open in another tab and never hand this page to the one they open.
DOMPurify.addHook('afterSanitizeAttributes', (node) => {
	if (node.tagName !== 'A') return;
	node.setAttribute('target', '_blank');
	node.setAttribute('rel', 'noopener noreferrer');
});

const TAGS = ['a', 'blockquote', 'br', 'code', 'del', 'em', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'hr', 'li', 'ol', 'p', 'pre', 'strong', 'ul'];

export function notes(text: string): string {
	const html = md.parse(text ?? '', { async: false }) as string;
	return DOMPurify.sanitize(html, { ALLOWED_TAGS: TAGS, ALLOWED_ATTR: ['href', 'start'], ALLOWED_URI_REGEXP: /^https?:/i });
}
