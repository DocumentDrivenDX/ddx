import createDOMPurify, { type WindowLike } from 'dompurify';
import { marked } from 'marked';

export type Resolve = {
	document(relPath: string): string | null;
	image(relPath: string): string | null;
};

const allowedTags =
	'h1 h2 h3 h4 h5 h6 p a ul ol li blockquote pre code em strong del hr br table thead tbody tr th td img sup sub'.split(
		' '
	);

// Bound the synchronous parser's work on the browser thread.
const maxMarkdownLength = 4096;

function isRelative(url: string): boolean {
	// eslint-disable-next-line no-control-regex -- Control characters make paths ineligible for resolution.
	return !/^(?:[a-z][a-z\d+.-]*:|[/#])|[\u0000-\u001f\u007f-\u009f\\]/i.test(url);
}

export function renderDocument(
	window: Window,
	markdown: string,
	resolve: Resolve
): DocumentFragment {
	if (markdown.length > maxMarkdownLength) return plainText(window, markdown);

	let html: string;
	try {
		html = marked.parse(markdown, { async: false });
	} catch {
		return plainText(window, markdown);
	}

	const purifier = createDOMPurify(window as Window & WindowLike);
	const fragment = purifier.sanitize(html, {
		RETURN_DOM_FRAGMENT: true,
		ALLOWED_TAGS: allowedTags,
		ALLOWED_ATTR: ['href', 'src', 'alt', 'title'],
		ALLOW_DATA_ATTR: false,
		ALLOW_ARIA_ATTR: false
	});
	if (!fragment) return window.document.createDocumentFragment();

	for (const element of fragment.querySelectorAll('a, img')) {
		if (element.tagName === 'A') {
			const href = element.getAttribute('href')?.trim() ?? '';
			if (/^https?:/i.test(href)) {
				element.setAttribute('href', href);
				element.setAttribute('target', '_blank');
				element.setAttribute('rel', 'noopener noreferrer');
				continue;
			}
			const path = href.split('#', 1)[0];
			const route = isRelative(href) && path.endsWith('.md') ? resolve.document(path) : null;
			if (route === null) {
				element.removeAttribute('href');
			} else {
				element.setAttribute('href', route);
			}
		} else {
			const src = element.getAttribute('src')?.trim() ?? '';
			const blob = src && isRelative(src) ? resolve.image(src) : null;
			if (blob === null) {
				element.replaceWith(window.document.createTextNode(element.getAttribute('alt') ?? ''));
			} else {
				element.setAttribute('src', blob);
			}
		}
	}
	return fragment;
}

function plainText(window: Window, markdown: string): DocumentFragment {
	const fragment = window.document.createDocumentFragment();
	const pre = window.document.createElement('pre');
	pre.textContent = markdown;
	fragment.append(pre);
	return fragment;
}
