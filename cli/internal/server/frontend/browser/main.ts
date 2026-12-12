import './style.css';
import { applySync } from '../src/browse/db/apply';
import {
	browseList,
	copyStatus,
	readDocument,
	searchDocuments,
	type Key
} from '../src/browse/db/queries';
import { format, openDocumentDatabase, schema } from '../src/browse/db/schema';
import { createMarkdownParser, renderDocument } from '../src/browse/sanitize';

function element<T extends HTMLElement>(id: string): T {
	return document.getElementById(id) as T;
}

function text<K extends keyof HTMLElementTagNameMap>(tag: K, value = '', css?: string) {
	const item = document.createElement(tag);
	item.textContent = value;
	if (css) item.className = css;
	return item;
}

const status = element('status');
const consent = element('consent');
const copyButton = element<HTMLButtonElement>('copy');
const refreshButton = element<HTMLButtonElement>('refresh');
const searchForm = element<HTMLFormElement>('search-form');
const searchInput = element<HTMLInputElement>('search');
const library = element('library');
const project = element<HTMLSelectElement>('project');
const navigation = element('documents');
const view = element('view');
const signInHint = 'Not signed in. Open a new link from the ddx terminal.';
const offline =
	'ddx is not running or the connection was lost. You can still read this tab’s copy.';

let database: Awaited<ReturnType<typeof openDocumentDatabase>> | undefined;
let catalog: Awaited<ReturnType<typeof browseList>> | undefined;
let token: string | undefined;
let exchange = 0;
let pending: Promise<void> | undefined;
let viewID = 0;
let confirmed = false;
let selected: Key | undefined;
let searchQuery = '';
const blobs = new Set<string>();
const parseMarkdown = createMarkdownParser();

class RequestError extends Error {
	constructor(
		readonly status: number,
		message: string
	) {
		super(message);
	}
}

async function post(path: string, credential: string, body?: unknown) {
	const response = await fetch(path, {
		method: 'POST',
		credentials: 'omit',
		cache: 'no-store',
		headers: {
			Authorization: 'Bearer ' + credential,
			...(body ? { 'Content-Type': 'application/json' } : {})
		},
		body: body ? JSON.stringify(body) : undefined
	});
	if (!response.ok) {
		const problem = await response.json().catch(() => null);
		throw new RequestError(response.status, problem?.message ?? problem?.error ?? '');
	}
	return response;
}

function displayError(err: unknown) {
	if (err instanceof RequestError) {
		if (err.status === 401) {
			token = undefined;
			status.textContent = signInHint;
		} else if (err.status === 503) status.textContent = 'ddx is preparing the copy. Try Refresh.';
		else if (err.status === 409 && err.message === 'format')
			status.textContent = 'ddx was updated. Open a new sign-in link.';
		else status.textContent = err.message || 'ddx could not complete the request.';
	} else if (err instanceof TypeError) {
		status.textContent = catalog
			? offline
			: 'Could not reach ddx. Start it and open a new sign-in link.';
	} else {
		status.textContent = 'Could not load the document copy. Try Refresh.';
	}
	refreshButton.disabled = !token;
}

async function signIn() {
	const fragment = location.hash;
	if (!fragment.startsWith('#t=')) return;
	const current = ++exchange;
	history.replaceState(history.state, '', location.pathname + location.search);
	try {
		const response = await post('/session', fragment.slice(3));
		const session = await response.json();
		if (current !== exchange) return;
		if (typeof session.token !== 'string' || !session.token)
			throw new Error('Missing session token');
		if (pending) await pending;
		if (current !== exchange) return;
		token = session.token;
		status.textContent = 'Signed in. The copy stays in this tab while it is open.';
		if (confirmed) await synchronize(false);
		else consent.hidden = false;
	} catch (err) {
		if (current === exchange) displayError(err);
	}
}

function documentURL(key: Key) {
	return '#doc=' + encodeURIComponent(JSON.stringify(key));
}

function routeKey(): Key | undefined {
	if (!location.hash.startsWith('#doc=')) return undefined;
	try {
		const key = JSON.parse(decodeURIComponent(location.hash.slice(5)));
		return Array.isArray(key) && key.length === 2 && key.every((value) => typeof value === 'string')
			? (key as Key)
			: undefined;
	} catch {
		return undefined;
	}
}

function documentLink(key: Key, title: string) {
	const link = text('a', title);
	link.href = documentURL(key);
	return link;
}

function updateNavigation() {
	if (!catalog) return;
	const name = project.value;
	const item = catalog.projects.find((p) => p.name === name);
	element('project-info').textContent = item
		? [
				item.revision ? item.revision.slice(0, 12) : 'No commit',
				item.dirty ? 'uncommitted changes' : '',
				'Scanned ' + new Date(item.scanned_at).toLocaleString()
			]
				.filter(Boolean)
				.join(' · ')
		: '';
	navigation.replaceChildren(
		...catalog.documents
			.filter((doc) => doc.key[0] === name)
			.map((doc) => {
				const li = text('li');
				const link = documentLink(doc.key, doc.title);
				if (selected && documentURL(selected) === link.hash)
					link.setAttribute('aria-current', 'page');
				li.append(link);
				return li;
			})
	);
}

function clearView() {
	view.scrollTop = 0;
	for (const url of blobs) URL.revokeObjectURL(url);
	blobs.clear();
	return ++viewID;
}

function resolvePath(current: string, reference: string) {
	try {
		const segments = current.split('/').slice(0, -1);
		for (const part of decodeURIComponent(reference).split('/')) {
			if (!part || part === '.') continue;
			if (part === '..') {
				if (!segments.length) return null;
				segments.pop();
			} else segments.push(part);
		}
		return segments.join('/');
	} catch {
		return null;
	}
}

const imageTypes: Record<string, string> = {
	png: 'image/png',
	gif: 'image/gif',
	jpg: 'image/jpeg',
	jpeg: 'image/jpeg',
	webp: 'image/webp'
};

async function showDocument(key: Key) {
	if (!database) return;
	const current = clearView();
	searchQuery = '';
	selected = key;
	if (Array.from(project.options).some((option) => option.value === key[0])) project.value = key[0];
	updateNavigation();
	view.replaceChildren(text('p', 'Opening document…'));
	const result = await readDocument(database, key);
	if (viewID !== current) return;
	if (!result) {
		view.replaceChildren(text('p', 'This document is unavailable in the current copy.'));
		return;
	}
	const { doc, relations, issues, assets } = result;
	const images = new Map<string, string>();
	const fragment = await renderDocument(
		window,
		doc.body,
		{
			document: (path) => {
				const destination = resolvePath(doc.path, path);
				const target = catalog?.documents.find(
					(candidate) => candidate.key[0] === key[0] && candidate.path === destination
				);
				return target ? documentURL(target.key) : null;
			},
			image: (path) => {
				if (current !== viewID) return null;
				const destination = resolvePath(doc.path, path);
				const asset = assets.find((item) => item.path === destination);
				if (!asset) return null;
				const existing = images.get(asset.path);
				if (existing) return existing;
				const mime = imageTypes[asset.path.split('.').pop()?.toLowerCase() ?? ''];
				if (!mime) return null;
				const url = URL.createObjectURL(new Blob([new Uint8Array(asset.data)], { type: mime }));
				images.set(asset.path, url);
				blobs.add(url);
				return url;
			}
		},
		parseMarkdown
	);
	if (viewID !== current) return;
	const reading = text('div', '', 'reading');
	const article = text('article');
	const first = fragment.firstElementChild;
	if (first?.tagName !== 'H1') article.append(text('h1', doc.title));
	article.append(fragment);
	if (doc.frontmatter) {
		const details = text('details');
		details.append(text('summary', 'Frontmatter'), text('pre', doc.frontmatter));
		article.append(details);
	}
	const details = text('section', '', 'detail');
	for (const [direction, title] of [
		['out', 'References'],
		['in', 'Referenced by']
	] as const) {
		const links = relations.filter((relation) => relation.direction === direction);
		if (!links.length) continue;
		const list = text('ul');
		for (const item of links) {
			const li = text('li');
			li.append(
				documentLink(item.key, item.title),
				text('div', [item.key[0], item.origin, item.kind].filter(Boolean).join(' · '), 'meta')
			);
			list.append(li);
		}
		details.append(text('h2', title), list);
	}
	if (issues.length) {
		const unresolved = text('ul');
		for (const issue of issues) unresolved.append(text('li', issue.message));
		details.append(text('h2', 'Document issues'), unresolved);
	}
	reading.append(article);
	if (details.childElementCount) reading.append(details);
	view.replaceChildren(text('p', key[0] + ' / ' + doc.path, 'meta'), reading);
}

async function showSearch(query: string) {
	if (!database) return;
	const current = clearView();
	searchQuery = query;
	selected = undefined;
	updateNavigation();
	const results = await searchDocuments(database, query);
	if (current !== viewID) return;
	view.replaceChildren(
		text('h1', 'Search results'),
		text('p', results.length + ' matching documents', 'meta')
	);
	const term = new RegExp(RegExp.escape(query), 'gi');
	for (const result of results) {
		const entry = text('section', '', 'result');
		const snippet = text('p');
		let previous = 0;
		for (const match of result.snippet.matchAll(term)) {
			snippet.append(result.snippet.slice(previous, match.index), text('mark', match[0]));
			previous = match.index + match[0].length;
		}
		snippet.append(result.snippet.slice(previous));
		entry.append(
			documentLink(result.key, result.title),
			text(
				'p',
				result.heading === result.title ? result.key[0] : result.key[0] + ' · ' + result.heading,
				'meta'
			),
			snippet
		);
		view.append(entry);
	}
}

function showLibrary() {
	clearView();
	selected = undefined;
	searchQuery = '';
	updateNavigation();
	view.replaceChildren(
		text('h1', 'Document library'),
		text(
			'p',
			catalog?.documents.length
				? 'Select a document or search across projects.'
				: 'No documents in the copy.'
		)
	);
}

async function synchronize(refresh: boolean) {
	if (!token || !confirmed || pending) return pending;
	const credential = token;
	refreshButton.disabled = true;
	pending = (async () => {
		try {
			status.textContent = refresh ? 'Refreshing…' : 'Syncing documents…';
			if (!database) {
				database = await openDocumentDatabase();
				await database.exec(schema);
			}
			const before = await copyStatus(database);
			if (refresh) await post('/api/refresh', credential);
			const answer = await (
				await post('/api/sync', credential, { format, position: before?.position ?? '' })
			).json();
			await applySync(database, answer);
			const copy = await copyStatus(database);
			if ('reset' in answer) {
				catalog = await browseList(database);
				const previous = project.value;
				project.replaceChildren(
					...catalog.projects.map((item) => {
						const option = text('option', item.name);
						option.value = item.name;
						return option;
					})
				);
				if (catalog.projects.some((item) => item.name === previous)) project.value = previous;
				element('failures').replaceChildren(
					...catalog.failures.map((issue) => text('li', issue.project + ': ' + issue.message))
				);
				library.hidden = searchForm.hidden = refreshButton.hidden = false;
				consent.hidden = true;
				const key = routeKey() ?? selected;
				if (searchQuery) await showSearch(searchQuery);
				else if (key) await showDocument(key);
				else showLibrary();
			}
			status.textContent = copy
				? 'Synced ' +
					new Date(copy.synced_at).toLocaleTimeString() +
					' · ' +
					copy.source +
					' · In this tab only'
				: 'No copy yet';
		} catch (err) {
			displayError(err);
		} finally {
			refreshButton.disabled = !token;
			copyButton.disabled = false;
		}
	})();
	try {
		await pending;
	} finally {
		pending = undefined;
	}
}

copyButton.addEventListener('click', () => {
	confirmed = true;
	copyButton.disabled = true;
	void synchronize(false);
});
refreshButton.addEventListener('click', () => void synchronize(true));
project.addEventListener('change', updateNavigation);
searchForm.addEventListener('submit', (event) => {
	event.preventDefault();
	const query = searchInput.value.trim();
	if (!query) return;
	history.replaceState(null, '', location.pathname);
	void showSearch(query).catch(displayError);
});
window.addEventListener('hashchange', () => {
	if (location.hash.startsWith('#t=')) void signIn();
	else if (catalog) {
		const key = routeKey();
		if (key) void showDocument(key).catch(displayError);
		else showLibrary();
	}
});
window.setInterval(() => {
	if (!document.hidden && database) void synchronize(false);
}, 30_000);
status.textContent = signInHint;
void signIn();
