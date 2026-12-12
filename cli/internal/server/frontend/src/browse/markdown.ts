import { marked } from 'marked';
import { parse, type DefaultTreeAdapterTypes } from 'parse5';

const maxHTMLLength = 1024 * 1024;
const maxHTMLNodes = 32000;
const maxHTMLDepth = 64;

export function parseMarkdownForSanitizer(markdown: string): string | null {
	try {
		const html = marked.parse(markdown, { async: false });
		if (html.length > maxHTMLLength || !withinTreeBudget(parse(html))) return null;
		return html;
	} catch {
		return null;
	}
}

function withinTreeBudget(root: DefaultTreeAdapterTypes.Node): boolean {
	// Check the browser-shaped tree, including implicit elements and templates.
	// Parsing and counting both run under the worker's time limit.
	let nodes = 0;
	function visit(node: DefaultTreeAdapterTypes.Node, depth: number): boolean {
		if (depth > maxHTMLDepth || ++nodes > maxHTMLNodes) return false;
		if ('content' in node && !visit(node.content, depth + 1)) return false;
		return !('childNodes' in node) || node.childNodes.every((child) => visit(child, depth + 1));
	}
	return visit(root, 0);
}
