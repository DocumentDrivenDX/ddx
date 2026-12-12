// @ts-expect-error jsdom does not ship TypeScript declarations.
import { JSDOM } from 'jsdom';
import { describe, expect, it, vi } from 'vitest';
import { renderDocument } from './sanitize';

const window = new JSDOM('').window as unknown as Window;

function render(markdown: string) {
	const resolve = {
		document: vi.fn((path: string) => (path === 'guide.md' ? '#guide' : null)),
		image: vi.fn((path: string) => (path === 'figure.png' ? 'blob:fixture' : null))
	};
	return { fragment: renderDocument(window, markdown, resolve), resolve };
}

describe('renderDocument', () => {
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
