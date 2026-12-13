import type { Key } from './queries';

// Fixtures describe copies in the page's row shape. encode turns them into
// the native NDJSON answer the server publishes, so tests exercise the same
// wire conversion production applies.
export type CopyFixture = {
	position: string;
	source: string;
	projects: { name: string; revision: string; dirty: boolean; scanned_at: string }[];
	nodes: { type: string; key: Key; fields: { title: string; path: string } }[];
	content: { key: Key; frontmatter: string; body: string }[];
	failed_projects: { name: string; reason: string }[];
	issues: { project: string; path: string; kind: string; message: string }[];
	assets: { project: string; path: string; data: string; documents: string[] }[];
	links: {
		type: string;
		key: Key;
		source: CopyFixture['nodes'][number];
		target: CopyFixture['nodes'][number];
		fields: { origin: string; kind: string };
	}[];
};

export function fullCopy(projects: string[], position = 'run.1.store'): CopyFixture {
	const projectRows = projects.map((name) => ({
		name,
		revision: 'revision',
		dirty: false,
		scanned_at: '2026-12-12T00:00:00Z'
	}));
	const nodes = projects.map((name) => ({
		type: 'document',
		key: [name, 'doc'] as Key,
		fields: { title: name, path: 'docs/doc.md' }
	}));
	return {
		position,
		source: 'truss test',
		projects: projectRows,
		nodes,
		content: nodes.map(({ key }) => ({
			key,
			frontmatter: '',
			body: '# Design\n\nReference for ' + key[0]
		})),
		failed_projects: [] as { name: string; reason: string }[],
		issues: [] as { project: string; path: string; kind: string; message: string }[],
		assets: [] as { project: string; path: string; data: string; documents: string[] }[],
		links: [] as CopyFixture['links']
	};
}

const cell = (text: string) => ({ kind: 'string', text });
const nodeAddress = (key: Key) => ({
	type: ['ddx-doc-browser', 'docs', 'Document'],
	key: key.map(cell)
});

export function encode(copy: CopyFixture): Uint8Array {
	const lines = [
		JSON.stringify({
			reset: true,
			source: copy.source,
			projects: copy.projects,
			failed_projects: copy.failed_projects,
			content: copy.content,
			issues: copy.issues,
			assets: copy.assets
		}),
		...copy.nodes.map((node) =>
			JSON.stringify({
				node: {
					...nodeAddress(node.key),
					version: '1',
					values: { payload: { kind: 'string', text: JSON.stringify(node.fields) } }
				}
			})
		),
		...copy.links.map((link) =>
			JSON.stringify({
				link: {
					type: ['ddx-doc-browser', 'docs', 'links'],
					key: [cell(link.key.join('/'))],
					source: nodeAddress(link.source.key),
					target: nodeAddress(link.target.key),
					version: '1',
					values: { payload: { kind: 'string', text: JSON.stringify(link.fields) } }
				}
			})
		),
		JSON.stringify({ position: copy.position, items: copy.nodes.length + copy.links.length })
	];
	return new TextEncoder().encode(lines.join('\n') + '\n');
}

// unchanged answers carry only the final line
export function tail(position: string, items = 0): Uint8Array {
	return new TextEncoder().encode(JSON.stringify({ position, items }) + '\n');
}