import createDOMPurify, { type WindowLike } from 'dompurify';

export type Resolve = {
	document(relPath: string): string | null;
	image(relPath: string): string | null;
};

const allowedTags =
	'h1 h2 h3 h4 h5 h6 p a ul ol li blockquote pre code em strong del hr br table thead tbody tr th td img sup sub'.split(
		' '
	);

// A pathological Markdown input can take seconds to tokenize. Parsing in a
// disposable worker keeps the page responsive and gives us a time limit.
const markdownTimeoutMs = 2000;

function isRelative(url: string): boolean {
	// eslint-disable-next-line no-control-regex -- Control characters make paths ineligible for resolution.
	return !/^(?:[a-z][a-z\d+.-]*:|[/#])|[\u0000-\u001f\u007f-\u009f\\]/i.test(url);
}

export async function renderDocument(
	window: Window,
	markdown: string,
	resolve: Resolve,
	parse = parseMarkdown
): Promise<DocumentFragment> {
	const html = await parse(markdown);
	if (html === null) return plainText(window, markdown);

	const purifier = createDOMPurify(window as Window & WindowLike);
	const fragment = purifier.sanitize(html, {
		RETURN_DOM_FRAGMENT: true,
		ALLOWED_TAGS: allowedTags,
		ALLOWED_ATTR: ['href', 'src', 'alt', 'title'],
		ALLOW_DATA_ATTR: false,
		ALLOW_ARIA_ATTR: false
	});
	if (!fragment) return plainText(window, markdown);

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

export function createMarkdownParser(keepAlive = true) {
	let worker: Worker | undefined;
	const start = () => {
		try {
			worker = new Worker(new URL('./markdown.worker.ts', import.meta.url), { type: 'module' });
		} catch {
			worker = undefined;
		}
	};
	if (keepAlive) start();
	let queue: Promise<string | null> = Promise.resolve(null);
	return (markdown: string) =>
		(queue = queue.then(
			() =>
				new Promise((resolve) => {
					if (!worker) start();
					const active = worker;
					if (!active) return resolve(null);
					const finish = (html: string | null, restart = false) => {
						clearTimeout(timer);
						active.onmessage = active.onerror = null;
						if (restart || !keepAlive) {
							active.terminate();
							worker = undefined;
						}
						resolve(html);
					};
					const timer = setTimeout(() => finish(null, true), markdownTimeoutMs);
					active.onmessage = ({ data }) => finish(typeof data === 'string' ? data : null);
					active.onerror = () => finish(null, true);
					try {
						active.postMessage(markdown);
					} catch {
						finish(null, true);
					}
				})
		));
}

const parseMarkdown = createMarkdownParser(false);

function plainText(window: Window, markdown: string): DocumentFragment {
	const fragment = window.document.createDocumentFragment();
	const note = window.document.createElement('p');
	note.textContent = 'Showing plain text because this document could not be rendered safely.';
	const pre = window.document.createElement('pre');
	pre.textContent = markdown;
	fragment.append(note, pre);
	return fragment;
}
