import createDOMPurify from 'dompurify';
// @ts-expect-error jsdom does not ship TypeScript declarations.
import { JSDOM } from 'jsdom';
import { marked } from 'marked';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { parseMarkdownForSanitizer } from './markdown';
import { renderDocument } from './sanitize';

vi.mock('dompurify', async (loadActual) => {
	const actual = await loadActual<typeof import('dompurify')>();
	return {
		...actual,
		default: vi.fn((...args: Parameters<typeof actual.default>) => {
			const purifier = actual.default(...args);
			vi.spyOn(purifier, 'sanitize');
			return purifier;
		})
	};
});

const window = new JSDOM('').window as unknown as Window;

async function render(markdown: string) {
	const resolve = {
		document: vi.fn((path: string) => (path === 'guide.md' ? '#guide' : null)),
		image: vi.fn((path: string) => (path === 'figure.png' ? 'blob:fixture' : null))
	};
	return { fragment: await renderDocument(window, markdown, resolve), resolve };
}

class MarkdownWorker {
	onmessage?: (event: { data: string | null }) => void;
	terminate = vi.fn();

	postMessage(markdown: string) {
		this.onmessage?.({ data: parseMarkdownForSanitizer(markdown) });
	}
}

beforeEach(() => {
	vi.stubGlobal('Worker', MarkdownWorker);
});
afterEach(() => {
	vi.unstubAllGlobals();
});

describe('renderDocument', () => {
	it('uses the exact element and attribute allowlists', async () => {
		await render('# Heading');
		const purifier = vi.mocked(createDOMPurify).mock.results.at(-1)?.value;
		expect(purifier?.sanitize).toHaveBeenCalledExactlyOnceWith(expect.any(String), {
			RETURN_DOM_FRAGMENT: true,
			ALLOWED_TAGS:
				'h1 h2 h3 h4 h5 h6 p a ul ol li blockquote pre code em strong del hr br table thead tbody tr th td img sup sub'.split(
					' '
				),
			ALLOWED_ATTR: ['href', 'src', 'alt', 'title'],
			ALLOW_DATA_ATTR: false,
			ALLOW_ARIA_ATTR: false
		});
	});

	it.each(['<frameset>', '<!-- note --><frameset>'])(
		'falls back to the complete original text for %s',
		async (prefix) => {
			const markdown = prefix + '\n\nText after the frameset';
			const { fragment } = await render(markdown);
			expect(fragment.querySelector('pre')?.textContent).toBe(markdown);
			expect(fragment.querySelector('frameset')).toBeNull();
		}
	);

	it('renders the original text when the Markdown parser fails', async () => {
		const parse = vi.spyOn(marked, 'parse').mockImplementationOnce(() => {
			throw new RangeError('parser fixture');
		});
		try {
			const markdown = '<b>literal</b>';
			const { fragment } = await render(markdown);
			expect(fragment.querySelector('pre')?.textContent).toBe(markdown);
			expect(fragment.querySelector('b')).toBeNull();
		} finally {
			parse.mockRestore();
		}
	});

	it.each([
		[
			'a small table that expands to a huge HTML grid',
			'|x'.repeat(500) + '|\n' + '|-'.repeat(500) + '|\n' + '|x|\n'.repeat(400)
		],
		['deep raw HTML', '<em>'.repeat(100) + 'text' + '</em>'.repeat(100)],
		['too many shallow nodes', '<i>x</i>'.repeat(17000)]
	])('shows plain text before sending %s to the sanitizer', async (_label, markdown) => {
		const calls = vi.mocked(createDOMPurify).mock.calls.length;
		const { fragment } = await render(markdown);
		expect(vi.mocked(createDOMPurify).mock.calls).toHaveLength(calls);
		expect(fragment.querySelector('p')?.textContent).toContain('Showing plain text');
		expect(fragment.querySelector('pre')?.textContent).toBe(markdown);
	});

	it('renders a long specification as structured Markdown', async () => {
		const section = [
			'## Acceptance criteria',
			'The document browser opens the project index and displays each document with its metadata.',
			'| Setting | Expected value |\n| --- | --- |\n| Source | Local project |',
			'Verify that the index links to the correct document and that the document opens.'
		].join('\n\n');
		const markdown = '# Feature Specification\n\n' + (section + '\n\n').repeat(400);
		expect(markdown.length).toBeGreaterThan(90000);
		const { fragment } = await render(markdown);
		expect(fragment.querySelector('h1')?.textContent).toBe('Feature Specification');
		expect(fragment.querySelector('table')).not.toBeNull();
	});

	it('terminates a stalled parser and displays the original text', async () => {
		vi.useFakeTimers();
		const terminate = vi.fn();
		vi.stubGlobal(
			'Worker',
			class {
				postMessage = vi.fn();
				terminate = terminate;
			}
		);
		try {
			const pending = render('# Slow document');
			await vi.advanceTimersByTimeAsync(2000);
			expect((await pending).fragment.querySelector('pre')?.textContent).toBe('# Slow document');
			expect(terminate).toHaveBeenCalledOnce();
		} finally {
			vi.useRealTimers();
		}
	});

	it.each([
		'<sCrIpT>fixture()</sCrIpT>',
		'<iframe src="/fixture"></iframe>',
		'<object data="/fixture"></object>',
		'<embed src="/fixture">',
		'<form><input name="fixture"></form>',
		'<style>p { color: red }</style>',
		'<svg><circle r="1"></circle></svg>',
		'<base href="/fixture/">',
		'<meta http-equiv="refresh" content="0; url=/fixture">',
		'<link rel="stylesheet" href="/fixture">'
	])('removes active markup %s', async (markup) => {
		const { fragment } = await render(markup);
		expect(
			fragment.querySelector(
				'script, iframe, object, embed, form, input, style, svg, base, meta, link'
			)
		).toBeNull();
	});

	it('strips handlers and attributes outside the allowlist', async () => {
		const { fragment } = await render(
			'<p onclick="fixture()" style="color:red" data-id="x" aria-hidden="true">Text</p>'
		);
		expect(fragment.querySelector('p')?.getAttributeNames()).toEqual([]);
	});

	it.each([
		'JaVaScRiPt:fixture()',
		'jav&#x61;script:fixture()',
		'java&#9;script:fixture()',
		'data:text/plain,fixture',
		'/api/x',
		'//host/guide.md',
		'&#47;&#47;host/guide.md',
		'guide.md&#10;#part',
		'folder\\guide.md',
		'unresolved.md'
	])('disables link destination %s', async (href) => {
		const { fragment, resolve } = await render(`<a href="${href}">label</a>`);
		expect(fragment.querySelector('a')?.textContent).toBe('label');
		expect(fragment.querySelector('a')?.hasAttribute('href')).toBe(false);
		if (href !== 'unresolved.md') expect(resolve.document).not.toHaveBeenCalled();
	});

	it.each([
		'https://host/figure.png',
		'/api/x',
		'//host/figure.png',
		'missing.png',
		'data:image/png;base64,eA=='
	])('replaces image %s with a text node', async (src) => {
		const { fragment, resolve } = await render(
			`<p><img src="${src}" alt="&lt;b&gt;alt&lt;/b&gt;"></p>`
		);
		const paragraph = fragment.querySelector('p');
		expect(paragraph?.childNodes).toHaveLength(1);
		expect(paragraph?.firstChild?.nodeType).toBe(3);
		expect(paragraph?.textContent).toBe('<b>alt</b>');
		if (src !== 'missing.png') expect(resolve.image).not.toHaveBeenCalled();
	});

	it('renders markdown and routes resolved paths through the supplied resolvers', async () => {
		const { fragment, resolve } = await render(
			'# Heading\n\n**bold** *emphasis* [Guide](guide.md#part) ![Figure](figure.png) [Outside](https://example.com/)'
		);
		expect(fragment.querySelector('h1')?.textContent).toBe('Heading');
		expect(fragment.querySelector('strong')?.textContent).toBe('bold');
		expect(fragment.querySelector('em')?.textContent).toBe('emphasis');
		expect(resolve.document).toHaveBeenCalledExactlyOnceWith('guide.md');
		expect(resolve.image).toHaveBeenCalledExactlyOnceWith('figure.png');
		expect(fragment.querySelector('a')?.getAttribute('href')).toBe('#guide');
		expect(fragment.querySelector('img')?.getAttribute('src')).toBe('blob:fixture');
		const outside = fragment.querySelectorAll('a')[1];
		expect(outside.getAttribute('href')).toBe('https://example.com/');
		expect(outside.getAttribute('target')).toBe('_blank');
		expect(outside.getAttribute('rel')).toBe('noopener noreferrer');
	});
});
