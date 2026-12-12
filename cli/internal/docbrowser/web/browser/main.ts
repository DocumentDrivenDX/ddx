import './style.css';
import { clearOffline, enableOffline, hasOfflineCache } from './offline';
import { openCopyWorker } from '../src/browse/db/client';
import {
	post,
	RequestError,
	RequestTimeoutError,
	withRequestTimeout
} from '../src/browse/db/network';
import type { Key, copyStatus } from '../src/browse/db/queries';
import {
	copyChannel,
	copyLock,
	CopyStorageError,
	deleteSavedCopy,
	readSavedCopy
} from '../src/browse/db/storage';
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
const clearButton = element<HTMLButtonElement>('clear');
const refreshButton = element<HTMLButtonElement>('refresh');
const searchForm = element<HTMLFormElement>('search-form');
const searchInput = element<HTMLInputElement>('search');
const library = element('library');
const project = element<HTMLSelectElement>('project');
const navigation = element('documents');
const view = element('view');
const signInHint = 'Not signed in. Open a new link from the ddx terminal.';
const offline = 'ddx is not running or the connection was lost.';
const copies = new BroadcastChannel(copyChannel);

let database: ReturnType<typeof openCopyWorker> | undefined;
let catalog: Awaited<ReturnType<ReturnType<typeof openCopyWorker>['list']>> | undefined;
let token: string | undefined;
let copy: Awaited<ReturnType<typeof copyStatus>> | undefined;
let saved = false;
let restorePending = false;
let copyEpoch = 0;
let clearing = false;
let syncAbort: AbortController | undefined;
let exchange = 0;
let pending: Promise<void> | undefined;
let viewID = 0;
let confirmed = false;
let selected: Key | undefined;
let lastRefreshFailure: string | undefined;
let requestedRoute = location.hash.startsWith('#t=') ? '' : location.hash;
let searchSequence = 0;
// Search terms stay in the tab, including when Back restores a search.
const searches = new Map<string, string>();
const blobs = new Set<string>();
const parseMarkdown = createMarkdownParser();

function age() {
	if (!copy || !saved) return '';
	const minutes = Math.max(
		0,
		Math.floor((Date.now() - new Date(copy.synced_at).getTime()) / 60_000)
	);
	if (minutes < 1) return 'Saved copy from less than a minute ago.';
	const [count, unit] =
		minutes < 60
			? [minutes, 'minute']
			: minutes < 24 * 60
				? [Math.floor(minutes / 60), 'hour']
				: [Math.floor(minutes / (24 * 60)), 'day'];
	return 'Saved copy from ' + count + ' ' + unit + (count === 1 ? '' : 's') + ' ago.';
}

function displayError(err: unknown) {
	if (err instanceof CopyStorageError) {
		status.textContent = saved
			? err.message + ' You can still read the saved copy. ' + age()
			: err.message;
	} else if (err instanceof RequestTimeoutError) {
		status.textContent = catalog
			? 'ddx took too long to respond. Try Refresh. ' + age()
			: 'ddx took too long to respond. Try loading the documents again.';
	} else if (err instanceof RequestError) {
		if (err.status === 401) {
			token = undefined;
			status.textContent = copy ? age() + ' ' + signInHint : signInHint;
		} else if (err.status === 503) status.textContent = 'ddx is preparing the copy. Try Refresh.';
		else if (err.status === 409 && err.message === 'format')
			status.textContent = 'ddx was updated. Reload this page and open a new sign-in link.';
		else if (err.status === 409 && err.message === 'busy')
			status.textContent = 'Another refresh is running. Try Refresh again shortly.';
		else status.textContent = err.message || 'ddx could not complete the request.';
	} else if (err instanceof TypeError) {
		status.textContent = catalog
			? offline +
				(saved
					? ' You can still read the saved copy. ' + age()
					: ' You can still read documents for this visit. They are not saved.')
			: 'Could not reach ddx. Start it and open a new sign-in link.';
	} else {
		status.textContent = catalog
			? 'Could not load the document copy. Try Refresh.'
			: 'Could not load the document copy. Start ddx and open a new sign-in link.';
	}
	refreshButton.disabled = !token;
}

async function signIn() {
	const fragment = location.hash;
	if (!fragment.startsWith('#t=')) return;
	const current = ++exchange;
	const params = new URLSearchParams(fragment.slice(1));
	const doc = params.get('doc');
	if (doc) requestedRoute = '#doc=' + encodeURIComponent(doc);
	history.replaceState(null, '', location.pathname + location.search + requestedRoute);
	try {
		const response = await post('/session', params.get('t') ?? '');
		const session = await response.json();
		if (current !== exchange) return;
		if (typeof session.token !== 'string' || !session.token)
			throw new Error('Missing session token');
		await initialCopy;
		if (pending) await pending;
		if (current !== exchange) return;
		token = session.token;
		status.textContent = 'Signed in. Load the documents to save a copy for offline reading.';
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

function releaseImages() {
	for (const url of blobs) URL.revokeObjectURL(url);
	blobs.clear();
}

function clearView() {
	view.scrollTop = 0;
	releaseImages();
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

async function showDocument(key: Key, preserve = false) {
	if (!database) return;
	const current = preserve ? ++viewID : clearView();
	selected = key;
	if (Array.from(project.options).some((option) => option.value === key[0])) project.value = key[0];
	updateNavigation();
	if (!preserve) view.replaceChildren(text('p', 'Opening document…'));
	const result = await database.document(key);
	if (viewID !== current) return;
	if (!result) {
		releaseImages();
		view.replaceChildren(text('p', 'This document is unavailable in the current copy.'));
		return;
	}
	const { doc, relations, issues, assets } = result;
	const images = new Map<string, string>();
	const nextBlobs = new Set<string>();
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
				nextBlobs.add(url);
				return url;
			}
		},
		parseMarkdown
	);
	if (viewID !== current) {
		for (const url of nextBlobs) URL.revokeObjectURL(url);
		return;
	}
	releaseImages();
	for (const url of nextBlobs) blobs.add(url);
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
	const previousScroll = view.scrollTop;
	view.replaceChildren(text('p', key[0] + ' / ' + doc.path, 'meta'), reading);
	document.title = doc.title + ' · DDx Documents';
	if (preserve) view.scrollTop = previousScroll;
	else {
		const heading = article.querySelector('h1');
		if (heading) {
			heading.tabIndex = -1;
			heading.focus({ preventScroll: true });
		}
	}
}

function snippetText(
	result: { snippet: string; clipped_start: boolean; clipped_end: boolean },
	query: string
) {
	const { snippet, clipped_start, clipped_end } = result;
	if (/[#*\x60|]/.test(query)) return snippet;
	const clean = snippet
		.replace(/(?:^|\n)#{1,6}[ \t]+|\*\*|\x60|\|/g, ' ')
		.replace(/\s+/g, ' ')
		.trim();
	const match = new RegExp(RegExp.escape(query), 'i').exec(clean);
	if (!match) return clean;
	// Trim partial words at the window edges while preserving the match.
	const start = clean.indexOf(' ');
	const end = clean.lastIndexOf(' ');
	const preview = clean.slice(
		clipped_start && start >= 0 && start < match.index ? start + 1 : 0,
		clipped_end && end >= match.index + match[0].length ? end : undefined
	);
	return (clipped_start ? '…' : '') + preview + (clipped_end ? '…' : '');
}

async function showSearch(query: string) {
	if (!database) return;
	const current = clearView();
	selected = undefined;
	updateNavigation();
	const results = await database.search(query);
	if (current !== viewID) return;
	document.title = 'Search results · DDx Documents';
	view.replaceChildren(
		text('h1', 'Search results'),
		text('p', results.length + ' matching documents', 'meta')
	);
	const term = new RegExp(RegExp.escape(query), 'gi');
	for (const result of results) {
		const entry = text('section', '', 'result');
		const snippet = text('p');
		const preview = snippetText(result, query);
		let previous = 0;
		for (const match of preview.matchAll(term)) {
			snippet.append(preview.slice(previous, match.index), text('mark', match[0]));
			previous = match.index + match[0].length;
		}
		snippet.append(preview.slice(previous));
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
	document.title = 'DDx Document Browser';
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

async function showRoute(preserve = false) {
	const query = searches.get(location.hash);
	if (query !== undefined) {
		searchInput.value = query;
		await showSearch(query);
		return;
	}
	searchInput.value = '';
	const key = routeKey();
	if (key)
		await showDocument(
			key,
			preserve && selected !== undefined && documentURL(selected) === documentURL(key)
		);
	else showLibrary();
}

function worker() {
	return (database ??= openCopyWorker(() => (database = undefined)));
}

async function displayCopy() {
	if (!database) return;
	const epoch = copyEpoch;
	const next = await database.list();
	if (epoch !== copyEpoch) return;
	catalog = next;
	catalog.documents.sort(
		(a, b) =>
			a.key[0].localeCompare(b.key[0]) ||
			a.title.localeCompare(b.title, undefined, { sensitivity: 'base' }) ||
			a.key[1].localeCompare(b.key[1])
	);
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
		...catalog.failures.map((issue) =>
			text(
				'li',
				[issue.project, issue.path === '.' ? '' : issue.path, issue.message]
					.filter(Boolean)
					.join(' · ')
			)
		)
	);
	library.hidden = searchForm.hidden = refreshButton.hidden = clearButton.hidden = false;
	refreshButton.disabled = !token;
	consent.hidden = true;
	await showRoute(true);
}

async function restoreCopy() {
	const epoch = copyEpoch;
	// Do not start the worker or fetch PGlite before consent on a fresh profile.
	const disk = await readSavedCopy();
	if (epoch !== copyEpoch || clearing) return;
	if (!disk) {
		if ((await hasOfflineCache()) && epoch === copyEpoch && !clearing) clearButton.hidden = false;
		return;
	}
	clearButton.hidden = false;
	const result = await worker().restore();
	if (epoch !== copyEpoch) return;
	if (result.problem) {
		status.textContent = result.problem + ' ' + signInHint;
		return;
	}
	if (!result.copy) return;
	copy = result.copy;
	saved = confirmed = true;
	await displayCopy();
	if (epoch !== copyEpoch) return;
	status.textContent = token ? age() : age() + ' ' + signInHint;
	// Reading an existing archive should not wait on repairing its shell. If
	// part of the cache was evicted, make it available again while ddx is up.
	void navigator.locks
		.request(copyLock, { ifAvailable: true }, (lock) => {
			if (lock && epoch === copyEpoch && !clearing) return enableOffline();
		})
		.catch((err: unknown) => {
			if (epoch === copyEpoch && !pending && !clearing) displayError(err);
		});
}

async function synchronize(refresh: boolean) {
	if (!token || !confirmed || pending || clearing) return pending;
	const credential = token;
	const epoch = copyEpoch;
	const abort = new AbortController();
	syncAbort = abort;
	refreshButton.disabled = true;
	pending = (async () => {
		try {
			status.textContent = refresh ? 'Refreshing…' : (lastRefreshFailure ?? 'Syncing documents…');
			let shellProblem = '';
			try {
				clearButton.hidden = false;
				await navigator.locks.request(copyLock, { signal: abort.signal }, enableOffline);
			} catch (err) {
				if (!(err instanceof CopyStorageError)) throw err;
				shellProblem = err.message;
			}
			if (epoch !== copyEpoch) return;
			if (refresh) {
				try {
					await withRequestTimeout(
						(signal) => post('/api/refresh', credential, undefined, signal),
						abort.signal
					);
				} catch (err) {
					if (
						epoch === copyEpoch &&
						err instanceof RequestError &&
						(err.status === 500 || err.status === 504)
					) {
						lastRefreshFailure = 'Refresh failed. ' + err.message;
					}
					throw err;
				}
			}
			if (epoch !== copyEpoch) return;
			let result = await worker().sync(credential, !shellProblem);
			if (epoch !== copyEpoch) return;
			copy = result.copy;
			saved = result.saved;
			if (result.reset || result.adopted || !catalog) await displayCopy();
			if (epoch !== copyEpoch) return;
			if (result.adopted && refresh) {
				// An explicit refresh also checks the server after displaying a
				// newer archive that was committed by another tab.
				result = await worker().sync(credential, !shellProblem);
				if (epoch !== copyEpoch) return;
				copy = result.copy;
				saved = result.saved;
				if (result.reset || result.adopted) await displayCopy();
			}
			if (epoch !== copyEpoch) return;
			if (result.reset && saved) copies.postMessage('updated');
			if (refresh || result.reset) lastRefreshFailure = undefined;
			status.textContent =
				lastRefreshFailure ??
				(copy && saved
					? 'Synced ' + new Date(copy.synced_at).toLocaleTimeString() + ' · ' + copy.source
					: copy
						? 'Documents are available for this visit and are not saved. ' +
							(result.storageProblem || shellProblem)
						: 'No copy yet');
		} catch (err) {
			if (epoch !== copyEpoch) return;
			displayError(err);
			if (lastRefreshFailure) status.textContent = lastRefreshFailure;
		} finally {
			if (epoch === copyEpoch) {
				refreshButton.disabled = !token;
				copyButton.disabled = false;
			}
		}
	})();
	try {
		await pending;
	} finally {
		pending = undefined;
		syncAbort = undefined;
		if (restorePending && !clearing) {
			restorePending = false;
			void restoreCopy().catch(displayError);
		}
	}
}

function forgetCopy() {
	++copyEpoch;
	++exchange;
	syncAbort?.abort();
	database?.close();
	database = undefined;
	copy = catalog = token = undefined;
	confirmed = saved = restorePending = false;
	requestedRoute = '';
	lastRefreshFailure = undefined;
	searches.clear();
	searchInput.value = '';
	clearView();
	selected = undefined;
	view.replaceChildren();
	document.title = 'DDx Document Browser';
	element('project-info').textContent = '';
	project.replaceChildren();
	navigation.replaceChildren();
	element('failures').replaceChildren();
	library.hidden = searchForm.hidden = refreshButton.hidden = consent.hidden = true;
	copyButton.disabled = false;
	history.replaceState(null, '', location.pathname);
}

function beginClear() {
	clearing = true;
	forgetCopy();
	clearButton.disabled = true;
	status.textContent = 'Clearing the saved copy…';
}

function endClear() {
	forgetCopy();
	clearing = false;
	clearButton.hidden = true;
	clearButton.disabled = false;
	status.textContent = 'Saved copy cleared. ' + signInHint;
}

clearButton.addEventListener('click', async () => {
	if (clearing) return;
	beginClear();
	copies.postMessage('clearing');
	try {
		await navigator.locks.request(copyLock, async () => {
			await deleteSavedCopy();
			await clearOffline();
		});
		endClear();
		copies.postMessage('cleared');
	} catch {
		clearing = false;
		clearButton.disabled = false;
		status.textContent = 'Could not clear all saved data. Try Clear the copy again.';
		copies.postMessage('clear failed');
	}
});

copies.onmessage = ({ data }) => {
	switch (data) {
		case 'clearing':
			beginClear();
			break;
		case 'cleared':
			endClear();
			break;
		case 'clear failed':
			clearing = false;
			clearButton.disabled = false;
			status.textContent = 'Could not clear all saved data. Try Clear the copy again.';
			break;
		case 'updated':
			if (!clearing && catalog) {
				if (pending) restorePending = true;
				else void restoreCopy().catch(displayError);
			}
			break;
	}
};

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
	const route = '#search=' + ++searchSequence;
	searches.set(route, query);
	location.hash = route;
});
window.addEventListener('hashchange', () => {
	if (location.hash.startsWith('#t=')) void signIn();
	else {
		requestedRoute = location.hash;
		if (catalog) void showRoute().catch(displayError);
	}
});
window.setInterval(() => {
	if (!document.hidden && database) void synchronize(false);
}, 30_000);
status.textContent = signInHint;
const initialCopy = restoreCopy().catch(async (err: unknown) => {
	displayError(err);
	if (await hasOfflineCache().catch(() => false)) clearButton.hidden = false;
});
void signIn();
