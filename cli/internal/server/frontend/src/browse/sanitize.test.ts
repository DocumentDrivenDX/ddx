import createDOMPurify from 'dompurify';
// @ts-expect-error jsdom does not ship TypeScript declarations.
import { JSDOM } from 'jsdom';
import { marked } from 'marked';
import { describe, expect, it, vi } from 'vitest';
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

function render(markdown: string) {
	const resolve = {
		document: vi.fn((path: string) => (path === 'guide.md' ? '#guide' : null)),
		image: vi.fn((path: string) => (path === 'figure.png' ? 'blob:fixture' : null))
	};
	return { fragment: renderDocument(window, markdown, resolve), resolve };
}

describe('renderDocument', () => {
	it('uses the exact element and attribute allowlists', () => {
		render('# Heading');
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
		'returns an empty fragment for %s',
		(markdown) => {
			const { fragment } = render(markdown);
			expect(fragment.nodeType).toBe(window.document.DOCUMENT_FRAGMENT_NODE);
			expect(fragment.childNodes).toHaveLength(0);
		}
	);

	it('renders the original text when the Markdown parser fails', () => {
		const parse = vi.spyOn(marked, 'parse').mockImplementationOnce(() => {
			throw new RangeError('parser fixture');
		});
		try {
			const markdown = '<b>literal</b>';
			const { fragment } = render(markdown);
			expect(fragment.firstElementChild?.tagName).toBe('PRE');
			expect(fragment.textContent).toBe(markdown);
			expect(fragment.querySelector('b')).toBeNull();
		} finally {
			parse.mockRestore();
		}
	});

	it('caps synchronous Markdown parsing at 4096 UTF-16 code units', () => {
		const parse = vi.spyOn(marked, 'parse');
		try {
			const atLimit = 'x'.repeat(4096);
			expect(render(atLimit).fragment.querySelector('p')?.textContent).toBe(atLimit);
			expect(parse).toHaveBeenCalledOnce();
			const overLimit = atLimit + 'x';
			expect(render(overLimit).fragment.querySelector('pre')?.textContent).toBe(overLimit);
			expect(parse).toHaveBeenCalledOnce();
		} finally {
			parse.mockRestore();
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
	])('removes active markup %s', (markup) => {
		const { fragment } = render(markup);
		expect(
			fragment.querySelector(
				'script, iframe, object, embed, form, input, style, svg, base, meta, link'
			)
		).toBeNull();
	});

	it('strips handlers and attributes outside the allowlist', () => {
		const { fragment } = render(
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
	])('disables link destination %s', (href) => {
		const { fragment, resolve } = render(`<a href="${href}">label</a>`);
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
	])('replaces image %s with a text node', (src) => {
		const { fragment, resolve } = render(`<p><img src="${src}" alt="&lt;b&gt;alt&lt;/b&gt;"></p>`);
		const paragraph = fragment.querySelector('p');
		expect(paragraph?.childNodes).toHaveLength(1);
		expect(paragraph?.firstChild?.nodeType).toBe(3);
		expect(paragraph?.textContent).toBe('<b>alt</b>');
		if (src !== 'missing.png') expect(resolve.image).not.toHaveBeenCalled();
	});

	it('renders markdown and routes resolved paths through the supplied resolvers', () => {
		const { fragment, resolve } = render(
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
